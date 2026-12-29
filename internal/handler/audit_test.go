package handler_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Kusaykin/go-telemetry/internal/audit"
	"github.com/Kusaykin/go-telemetry/internal/handler"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type fakeAuditor struct {
	events []audit.Event
}

func (f *fakeAuditor) Publish(e audit.Event) { f.events = append(f.events, e) }

func TestAudit(t *testing.T) {
	const (
		gauge = `{"id":"Alloc","type":"gauge","value":1}`
		batch = `[` + gauge + `,{"id":"PollCount","type":"counter","delta":2}]`
	)

	errStore := errors.New("db is down")

	tests := []struct {
		name       string
		method     string // пусто — POST
		path       string
		body       string
		signed     bool // сервер требует подпись, а запрос её не содержит
		storeErr   error
		wantStatus int
		want       []string // nil — события нет
	}{
		{name: "gauge в URL", path: "/update/gauge/Alloc/1", wantStatus: http.StatusOK, want: []string{"Alloc"}},
		{name: "counter в URL", path: "/update/counter/PollCount/1", wantStatus: http.StatusOK, want: []string{"PollCount"}},
		{name: "JSON", path: "/update", body: gauge, wantStatus: http.StatusOK, want: []string{"Alloc"}},
		{name: "батч", path: "/updates/", body: batch, wantStatus: http.StatusOK, want: []string{"Alloc", "PollCount"}},
		{name: "батч с повторами", path: "/updates/", body: `[` + gauge + `,{"id":"Sys","type":"gauge","value":1},` + gauge + `]`, wantStatus: http.StatusOK, want: []string{"Alloc", "Sys"}},
		{name: "пустой батч", path: "/updates/", body: `[]`, wantStatus: http.StatusOK},
		{name: "неверное значение в URL", path: "/update/gauge/Alloc/x", wantStatus: http.StatusBadRequest},
		{name: "неверный JSON", path: "/update", body: `{`, wantStatus: http.StatusBadRequest},
		{name: "неверный батч", path: "/updates/", body: `[` + gauge + `,null]`, wantStatus: http.StatusBadRequest},
		{name: "нет подписи", path: "/updates/", body: batch, signed: true, wantStatus: http.StatusBadRequest},
		{name: "ошибка хранилища, URL", path: "/update/gauge/Alloc/1", storeErr: errStore, wantStatus: http.StatusInternalServerError},
		{name: "ошибка хранилища, JSON", path: "/update", body: gauge, storeErr: errStore, wantStatus: http.StatusInternalServerError},
		{name: "ошибка хранилища, батч", path: "/updates/", body: batch, storeErr: errStore, wantStatus: http.StatusInternalServerError},
		{name: "чтение по URL", method: http.MethodGet, path: "/value/gauge/Sys", wantStatus: http.StatusOK},
		{name: "чтение JSON", path: "/value/", body: `{"id":"Sys","type":"gauge"}`, wantStatus: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStorage()
			store.gauges["Sys"] = 1
			store.err = tt.storeErr
			auditor := &fakeAuditor{}

			method := tt.method
			if method == "" {
				method = http.MethodPost
			}

			signingKey := ""
			if tt.signed {
				signingKey = "any"
			}

			req := httptest.NewRequest(method, tt.path, strings.NewReader(tt.body))
			req.RemoteAddr = "192.168.0.42:5000"
			rec := httptest.NewRecorder()
			before := time.Now().Unix()

			handler.NewRouter(store, nil, zap.NewNop(), signingKey, auditor).ServeHTTP(rec, req)

			require.Equal(t, tt.wantStatus, rec.Code)
			if tt.want == nil {
				assert.Empty(t, auditor.events)
				return
			}

			require.Len(t, auditor.events, 1)
			got := auditor.events[0]
			assert.Equal(t, tt.want, got.Metrics)
			assert.Equal(t, "192.168.0.42", got.IPAddress)
			assert.GreaterOrEqual(t, got.TS, before)
			assert.LessOrEqual(t, got.TS, time.Now().Unix())
		})
	}
}

func TestAuditIPAddress(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		want       string
	}{
		{"IPv4", "192.168.0.42:5000", "192.168.0.42"},
		{"IPv6", "[2001:db8::1]:5000", "2001:db8::1"},
		{"без порта", "192.168.0.42", "192.168.0.42"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			auditor := &fakeAuditor{}
			req := httptest.NewRequest(http.MethodPost, "/update/gauge/Alloc/1", nil)
			req.RemoteAddr = tt.remoteAddr
			req.Header.Set("X-Forwarded-For", "10.0.0.1")
			req.Header.Set("X-Real-IP", "10.0.0.1")

			handler.NewRouter(newFakeStorage(), nil, zap.NewNop(), "", auditor).ServeHTTP(httptest.NewRecorder(), req)

			require.Len(t, auditor.events, 1)
			assert.Equal(t, tt.want, auditor.events[0].IPAddress)
		})
	}
}

func TestAuditEventDoesNotKeepBatchCapacity(t *testing.T) {
	const metric = `{"id":"Alloc","type":"gauge","value":1}`

	auditor := &fakeAuditor{}
	router := handler.NewRouter(newFakeStorage(), nil, zap.NewNop(), "", auditor)

	body := "[" + strings.Repeat(metric+",", 9999) + metric + "]"
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/updates/", strings.NewReader(body)))

	require.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, auditor.events, 1)
	assert.Equal(t, []string{"Alloc"}, auditor.events[0].Metrics)
	assert.LessOrEqual(t, cap(auditor.events[0].Metrics), 2, "событие ждёт в очереди и не должно удерживать память под весь пакет")
}
