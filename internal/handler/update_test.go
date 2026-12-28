package handler_test

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Kusaykin/go-telemetry/internal/handler"
	models "github.com/Kusaykin/go-telemetry/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type fakeStorage struct {
	gauges   map[string]float64
	counters map[string]int64
	err      error // если задана, её возвращает любой метод
}

func newFakeStorage() *fakeStorage {
	return &fakeStorage{
		gauges:   make(map[string]float64),
		counters: make(map[string]int64),
	}
}

func (f *fakeStorage) UpdateGauge(_ context.Context, name string, value float64) error {
	if f.err != nil {
		return f.err
	}

	f.gauges[name] = value

	return nil
}

func (f *fakeStorage) UpdateCounter(_ context.Context, name string, delta int64) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}

	f.counters[name] += delta

	return f.counters[name], nil
}

func (f *fakeStorage) UpdateBatch(_ context.Context, metrics []models.Metrics) error {
	if f.err != nil {
		return f.err
	}

	gauges, counters, err := models.Collapse(metrics)
	if err != nil {
		return err
	}

	maps.Copy(f.gauges, gauges)
	for name, delta := range counters {
		f.counters[name] += delta
	}

	return nil
}

func (f *fakeStorage) Gauge(_ context.Context, name string) (float64, bool, error) {
	value, ok := f.gauges[name]

	return value, ok, f.err
}

func (f *fakeStorage) Counter(_ context.Context, name string) (int64, bool, error) {
	delta, ok := f.counters[name]

	return delta, ok, f.err
}

func (f *fakeStorage) Gauges(context.Context) (map[string]float64, error) {
	return maps.Clone(f.gauges), f.err
}

func (f *fakeStorage) Counters(context.Context) (map[string]int64, error) {
	return maps.Clone(f.counters), f.err
}

func do(store handler.Storage, method, path string) *httptest.ResponseRecorder {
	return doBody(store, method, path, "")
}

func doBody(store handler.Storage, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.NewRouter(store, nil, zap.NewNop(), "", nil).ServeHTTP(rec, req)

	return rec
}

func TestUpdateGauge(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  float64
	}{
		{"целое", "527", 527},
		{"дробное", "12.5", 12.5},
		{"отрицательное", "-0.25", -0.25},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStorage()

			rec := do(store, http.MethodPost, "/update/gauge/Alloc/"+tt.value)

			require.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, "text/plain; charset=utf-8", rec.Header().Get("Content-Type"))
			assert.Equal(t, tt.want, store.gauges["Alloc"])
		})
	}
}

func TestUpdateCounter(t *testing.T) {
	store := newFakeStorage()

	rec := do(store, http.MethodPost, "/update/counter/PollCount/5")
	require.Equal(t, http.StatusOK, rec.Code)

	rec = do(store, http.MethodPost, "/update/counter/PollCount/10")
	require.Equal(t, http.StatusOK, rec.Code)

	assert.Equal(t, int64(15), store.counters["PollCount"])
}

func TestUpdateEmptyName(t *testing.T) {
	store := newFakeStorage()

	rec := do(store, http.MethodPost, "/update/gauge//12.5")

	require.Equal(t, http.StatusNotFound, rec.Code)
	assert.Empty(t, store.gauges)
	assert.Empty(t, store.counters)
}

func TestUpdateBadRequest(t *testing.T) {
	tests := []struct {
		name string
		path string
	}{
		{"нечисловое значение gauge", "/update/gauge/Alloc/none"},
		{"gauge NaN", "/update/gauge/Alloc/NaN"},
		{"gauge +Inf", "/update/gauge/Alloc/+Inf"},
		{"gauge -Inf", "/update/gauge/Alloc/-Inf"},
		{"дробное значение counter", "/update/counter/PollCount/12.5"},
		{"неизвестный тип метрики", "/update/histogram/Alloc/1"},
		{"слишком длинное имя", "/update/gauge/" + strings.Repeat("a", models.MaxIDLength+1) + "/1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStorage()

			rec := do(store, http.MethodPost, tt.path)

			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Empty(t, store.gauges)
			assert.Empty(t, store.counters)
		})
	}
}

func TestUpdateJSONGauge(t *testing.T) {
	store := newFakeStorage()

	rec := doBody(store, http.MethodPost, "/update", `{"id":"LastGC","type":"gauge","value":1744184459}`)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.JSONEq(t, `{"id":"LastGC","type":"gauge","value":1744184459}`, rec.Body.String())
	assert.Equal(t, float64(1744184459), store.gauges["LastGC"])
}

func TestUpdateJSONCounter(t *testing.T) {
	store := newFakeStorage()

	rec := doBody(store, http.MethodPost, "/update", `{"id":"PollCount","type":"counter","delta":5}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"id":"PollCount","type":"counter","delta":5}`, rec.Body.String())

	rec = doBody(store, http.MethodPost, "/update", `{"id":"PollCount","type":"counter","delta":10}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.JSONEq(t, `{"id":"PollCount","type":"counter","delta":15}`, rec.Body.String())

	assert.Equal(t, int64(15), store.counters["PollCount"])
}

func TestUpdateMaxLengthName(t *testing.T) {
	store := newFakeStorage()
	name := strings.Repeat("a", models.MaxIDLength)

	rec := do(store, http.MethodPost, "/update/gauge/"+name+"/1")
	require.Equal(t, http.StatusOK, rec.Code)

	name = strings.Repeat("я", models.MaxIDLength)
	rec = doBody(store, http.MethodPost, "/update", `{"id":"`+name+`","type":"counter","delta":1}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, int64(1), store.counters[name])
}

func TestUpdateJSONErrors(t *testing.T) {
	tests := []struct {
		name string
		body string
		want int
	}{
		{"битый JSON", `{"id":`, http.StatusBadRequest},
		{"пустое тело", ``, http.StatusBadRequest},
		{"тело null", `null`, http.StatusBadRequest},
		{"слишком большое тело", `{"id":"` + strings.Repeat("a", 5<<10) + `","type":"gauge","value":1}`, http.StatusRequestEntityTooLarge},
		{"неизвестный тип", `{"id":"Alloc","type":"histogram","value":1}`, http.StatusBadRequest},
		{"gauge без value", `{"id":"Alloc","type":"gauge","delta":1}`, http.StatusBadRequest},
		{"counter без delta", `{"id":"PollCount","type":"counter","value":1}`, http.StatusBadRequest},
		{"пустой id", `{"id":"","type":"gauge","value":1}`, http.StatusNotFound},
		{"слишком длинный id", `{"id":"` + strings.Repeat("я", models.MaxIDLength+1) + `","type":"gauge","value":1}`, http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStorage()

			rec := doBody(store, http.MethodPost, "/update", tt.body)

			assert.Equal(t, tt.want, rec.Code)
			assert.Empty(t, store.gauges)
			assert.Empty(t, store.counters)
		})
	}
}
