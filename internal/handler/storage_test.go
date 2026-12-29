package handler_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Kusaykin/go-telemetry/internal/handler"
	models "github.com/Kusaykin/go-telemetry/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestErrorLogLevel(t *testing.T) {
	const batch = `[{"id":"PollCount","type":"counter","delta":1}]`

	overflow := fmt.Errorf("update counter PollCount: %w", models.ErrCounterOverflow)

	tests := []struct {
		name       string
		path       string
		body       string
		storeErr   error
		wantStatus int
		wantLevel  zapcore.Level
	}{
		{"некорректный пакет", "/updates/", `[{"id":`, nil, http.StatusBadRequest, zapcore.DebugLevel},
		{"слишком большой пакет", "/updates/", "[" + strings.Repeat(" ", 1<<20) + "]", nil, http.StatusRequestEntityTooLarge, zapcore.DebugLevel},
		{"метрику отклонило хранилище", "/updates/", batch, &models.InvalidMetricError{Err: models.ErrCounterOverflow}, http.StatusBadRequest, zapcore.DebugLevel},
		{"переполнение счётчика", "/update/counter/PollCount/1", "", overflow, http.StatusBadRequest, zapcore.DebugLevel},
		{"ошибка хранилища, пакет", "/updates/", batch, errors.New("db is down"), http.StatusInternalServerError, zapcore.ErrorLevel},
		{"ошибка хранилища", "/update/counter/PollCount/1", "", errors.New("db is down"), http.StatusInternalServerError, zapcore.ErrorLevel},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zapcore.DebugLevel)
			store := newFakeStorage()
			store.err = tt.storeErr

			rec := httptest.NewRecorder()
			handler.NewRouter(store, nil, zap.New(core), "", nil).
				ServeHTTP(rec, httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(tt.body)))
			require.Equal(t, tt.wantStatus, rec.Code)

			reasons := logs.Filter(func(e observer.LoggedEntry) bool { return e.Message != "request" }).All()
			require.Len(t, reasons, 1)
			assert.Equal(t, tt.wantLevel, reasons[0].Level)
			assert.NotEmpty(t, reasons[0].ContextMap()["error"])
		})
	}
}

func TestStorageErrorReturns500(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"обновление gauge", http.MethodPost, "/update/gauge/Alloc/1.5", ""},
		{"обновление counter", http.MethodPost, "/update/counter/PollCount/1", ""},
		{"обновление gauge JSON", http.MethodPost, "/update/", `{"id":"Alloc","type":"gauge","value":1.5}`},
		{"обновление counter JSON", http.MethodPost, "/update/", `{"id":"PollCount","type":"counter","delta":1}`},
		{"значение gauge", http.MethodGet, "/value/gauge/Alloc", ""},
		{"значение counter", http.MethodGet, "/value/counter/PollCount", ""},
		{"значение gauge JSON", http.MethodPost, "/value/", `{"id":"Alloc","type":"gauge"}`},
		{"значение counter JSON", http.MethodPost, "/value/", `{"id":"PollCount","type":"counter"}`},
		{"список метрик", http.MethodGet, "/", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStorage()
			store.err = errors.New("db is down")

			rec := doBody(store, tt.method, tt.path, tt.body)

			assert.Equal(t, http.StatusInternalServerError, rec.Code)
		})
	}
}

func TestCounterOverflowReturns400(t *testing.T) {
	tests := []struct {
		name string
		path string
		body string
	}{
		{"обновление counter", "/update/counter/PollCount/1", ""},
		{"обновление counter JSON", "/update/", `{"id":"PollCount","type":"counter","delta":1}`},
		{"батч", "/updates/", `[{"id":"PollCount","type":"counter","delta":1}]`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStorage()
			store.err = fmt.Errorf("update counter PollCount: %w", models.ErrCounterOverflow)

			rec := doBody(store, http.MethodPost, tt.path, tt.body)

			assert.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}
