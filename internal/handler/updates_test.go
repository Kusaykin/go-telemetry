package handler_test

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Kusaykin/go-telemetry/internal/compress"
	"github.com/Kusaykin/go-telemetry/internal/handler"
	models "github.com/Kusaykin/go-telemetry/internal/model"
	"github.com/Kusaykin/go-telemetry/internal/repository"
	"github.com/Kusaykin/go-telemetry/internal/sign"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestUpdates(t *testing.T) {
	store := newFakeStorage()
	store.counters["PollCount"] = 1

	rec := doBody(store, http.MethodPost, "/updates/", `[
		{"id":"Alloc","type":"gauge","value":1.5},
		{"id":"Alloc","type":"gauge","value":2.5},
		{"id":"PollCount","type":"counter","delta":2},
		{"id":"PollCount","type":"counter","delta":3}
	]`)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.JSONEq(t, `{}`, rec.Body.String())
	assert.Equal(t, 2.5, store.gauges["Alloc"])
	assert.Equal(t, int64(6), store.counters["PollCount"])
}

func TestUpdatesEmptyBatch(t *testing.T) {
	store := newFakeStorage()

	rec := doBody(store, http.MethodPost, "/updates/", `[]`)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, store.gauges)
	assert.Empty(t, store.counters)
}

func TestUpdatesErrors(t *testing.T) {
	tests := []struct {
		name string
		body string
		want int
	}{
		{"null", `null`, http.StatusBadRequest},
		{"битый JSON", `[{"id":`, http.StatusBadRequest},
		{"объект вместо массива", `{"id":"Alloc","type":"gauge","value":1}`, http.StatusBadRequest},
		{"gauge без значения", `[{"id":"Alloc","type":"gauge","value":1},{"id":"Sys","type":"gauge"}]`, http.StatusBadRequest},
		{"неизвестный тип", `[{"id":"Alloc","type":"histogram","value":1}]`, http.StatusBadRequest},
		{"пустой id", `[{"id":"Alloc","type":"gauge","value":1},{"id":"","type":"gauge","value":1}]`, http.StatusBadRequest},
		{"слишком длинный id", `[{"id":"Alloc","type":"gauge","value":1},{"id":"` + strings.Repeat("a", models.MaxIDLength+1) + `","type":"gauge","value":1}]`, http.StatusBadRequest},
		{"null-элемент", `[null]`, http.StatusBadRequest},
		{"null после валидной метрики", `[{"id":"Alloc","type":"gauge","value":1}, null]`, http.StatusBadRequest},
		{"мусор после массива", `[{"id":"Alloc","type":"gauge","value":1}] x`, http.StatusBadRequest},
		{"слишком большое тело", `[` + strings.Repeat(" ", 1<<20) + `]`, http.StatusRequestEntityTooLarge},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStorage()

			rec := doBody(store, http.MethodPost, "/updates/", tt.body)

			assert.Equal(t, tt.want, rec.Code)
			// батч невалиден — ничего не записано, даже валидные метрики
			assert.Empty(t, store.gauges)
			assert.Empty(t, store.counters)
		})
	}
}

func TestUpdatesLogsRejectReason(t *testing.T) {
	tests := []struct {
		name   string
		body   string
		want   map[string]any
		reason string
	}{
		{
			name:   "невалидная метрика",
			body:   `[{"id":"Alloc","type":"gauge","value":1},{"id":"Sys","type":"gauge"}]`,
			want:   map[string]any{"status": int64(http.StatusBadRequest), "index": int64(1), "id": "Sys", "type": "gauge"},
			reason: "value is not set",
		},
		{
			name:   "пустой id",
			body:   `[{"id":"","type":"counter","delta":1}]`,
			want:   map[string]any{"status": int64(http.StatusBadRequest), "index": int64(0), "id": ""},
			reason: "metric id is empty",
		},
		{
			name:   "null-элемент",
			body:   `[{"id":"Alloc","type":"gauge","value":1}, null]`,
			want:   map[string]any{"status": int64(http.StatusBadRequest), "index": int64(1), "id": ""},
			reason: "metric id is empty",
		},
		{
			name:   "битый JSON",
			body:   `[{"id":`,
			want:   map[string]any{"status": int64(http.StatusBadRequest)},
			reason: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zapcore.DebugLevel)
			req := httptest.NewRequest(http.MethodPost, "/updates/", strings.NewReader(tt.body))
			rec := httptest.NewRecorder()

			handler.NewRouter(newFakeStorage(), nil, zap.New(core), "", nil).ServeHTTP(rec, req)

			entries := logs.FilterMessage("updates: batch rejected").All()
			require.Len(t, entries, 1)

			fields := entries[0].ContextMap()
			for k, v := range tt.want {
				assert.Equal(t, v, fields[k], k)
			}
			assert.Contains(t, fields["error"], tt.reason)
		})
	}
}

func TestUpdatesStorageError(t *testing.T) {
	store := newFakeStorage()
	store.err = errors.New("db is down")

	rec := doBody(store, http.MethodPost, "/updates/", `[{"id":"Alloc","type":"gauge","value":1}]`)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestUpdatesGzip(t *testing.T) {
	store := newFakeStorage()

	req := httptest.NewRequest(http.MethodPost, "/updates/",
		bytes.NewReader(gzipBody(t, `[{"id":"PollCount","type":"counter","delta":5}]`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	rec := httptest.NewRecorder()

	handler.NewRouter(store, nil, zap.NewNop(), "", nil).ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, int64(5), store.counters["PollCount"])
}

func TestUpdatesSigned(t *testing.T) {
	const (
		key  = "secret"
		body = `[{"id":"PollCount","type":"counter","delta":5}]`
	)

	tests := []struct {
		name      string
		hash      string
		want      int
		wantDelta int64
	}{
		{"верная подпись", sign.Sum([]byte(body), []byte(key)), http.StatusOK, 5},
		{"без подписи", "", http.StatusBadRequest, 0},
		{"неверная подпись", sign.Sum([]byte(body), []byte("other")), http.StatusBadRequest, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStorage()
			req := httptest.NewRequest(http.MethodPost, "/updates/", bytes.NewReader(gzipBody(t, body)))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Content-Encoding", "gzip")
			if tt.hash != "" {
				req.Header.Set(sign.Header, tt.hash)
			}
			rec := httptest.NewRecorder()

			handler.NewRouter(store, nil, zap.NewNop(), key, nil).ServeHTTP(rec, req)

			require.Equal(t, tt.want, rec.Code)
			assert.Equal(t, tt.wantDelta, store.counters["PollCount"])
			assert.True(t, sign.Verify(rec.Body.Bytes(), []byte(key), rec.Header().Get(sign.Header)))
		})
	}
}

func TestRouterUnsignedWithKey(t *testing.T) {
	const key = "secret"

	tests := []struct {
		name   string
		method string
		path   string
		body   string
		want   int
	}{
		{"HTML-страница", http.MethodGet, "/", "", http.StatusOK},
		{"значение по URL", http.MethodGet, "/value/gauge/Alloc", "", http.StatusOK},
		{"значение JSON", http.MethodPost, "/value/", `{"id":"Alloc","type":"gauge"}`, http.StatusOK},
		{"обновление по URL", http.MethodPost, "/update/gauge/Alloc/1", "", http.StatusBadRequest},
		{"обновление JSON", http.MethodPost, "/update/", `{"id":"Alloc","type":"gauge","value":1}`, http.StatusBadRequest},
		{"пакетное обновление", http.MethodPost, "/updates/", `[{"id":"Alloc","type":"gauge","value":1}]`, http.StatusBadRequest},
		{"неизвестный путь", http.MethodPost, "/unknown", "", http.StatusNotFound},
		{"GET вместо POST на обновлении", http.MethodGet, "/update/gauge/Alloc/1", "", http.StatusMethodNotAllowed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStorage()
			store.gauges["Alloc"] = 12.5

			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			if tt.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			rec := httptest.NewRecorder()

			handler.NewRouter(store, nil, zap.NewNop(), key, nil).ServeHTTP(rec, req)

			require.Equal(t, tt.want, rec.Code)
			assert.Equal(t, 12.5, store.gauges["Alloc"], "неподписанный запрос не должен менять метрики")
			assert.True(t, sign.Verify(rec.Body.Bytes(), []byte(key), rec.Header().Get(sign.Header)),
				"ответ должен быть подписан")
		})
	}
}

func TestUpdatesConcurrentRequestsDoNotMix(t *testing.T) {
	const (
		key      = "concurrent-test"
		clients  = 16
		requests = 50
	)

	store := repository.NewMemStorage()
	router := handler.NewRouter(store, store, zap.NewNop(), key, nil)

	var wg sync.WaitGroup
	for c := range clients {
		wg.Go(func() {
			for i := range requests {
				id := fmt.Sprintf("m%d_%d_%s", c, i, strings.Repeat("x", (c*7+i)%100))
				body := []byte(fmt.Sprintf(`[{"id":%q,"type":"gauge","value":%d},{"id":"c%d","type":"counter","delta":1}]`, id, c*1000+i, c))
				zipped, err := compress.Compress(body)
				if !assert.NoError(t, err) {
					return
				}

				req := httptest.NewRequest(http.MethodPost, "/updates/", bytes.NewReader(zipped))
				req.Header.Set("Content-Encoding", "gzip")
				req.Header.Set(sign.Header, sign.Sum(body, []byte(key)))
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				assert.Equal(t, http.StatusOK, rec.Code)

				value, ok, err := store.Gauge(t.Context(), id)
				assert.NoError(t, err)
				assert.True(t, ok, id)
				assert.Equal(t, float64(c*1000+i), value)
			}
		})
	}
	wg.Wait()

	counters, err := store.Counters(t.Context())
	require.NoError(t, err)
	assert.Len(t, counters, clients)
	for name, value := range counters {
		assert.EqualValues(t, requests, value, name)
	}

	gauges, err := store.Gauges(t.Context())
	require.NoError(t, err)
	assert.Len(t, gauges, clients*requests)
}

func TestUpdatesLogIsBounded(t *testing.T) {
	long := strings.Repeat("ж", 100_000)

	tests := []struct {
		name string
		body string
	}{
		{"мусор после JSON", `[]` + long},
		{"длинный id", `[{"id":"` + long + `","type":"gauge","value":1}]`},
		{"длинный тип", `[{"id":"Alloc","type":"` + long + `","value":1}]`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			encoder := zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig())
			log := zap.New(zapcore.NewCore(encoder, zapcore.AddSync(&out), zapcore.DebugLevel))

			store := repository.NewMemStorage()
			router := handler.NewRouter(store, store, log, "", nil)

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/updates/", strings.NewReader(tt.body)))

			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Contains(t, out.String(), "updates: batch rejected")
			assert.Less(t, out.Len(), 2048, "размер лога не должен зависеть от тела запроса")
			assert.NotContains(t, out.String(), `\ufffd`, "символ не должен обрезаться посередине")
		})
	}
}
