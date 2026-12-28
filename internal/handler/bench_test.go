package handler_test

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/Kusaykin/go-telemetry/internal/audit"
	"github.com/Kusaykin/go-telemetry/internal/compress"
	"github.com/Kusaykin/go-telemetry/internal/handler"
	models "github.com/Kusaykin/go-telemetry/internal/model"
	"github.com/Kusaykin/go-telemetry/internal/repository"
	"github.com/Kusaykin/go-telemetry/internal/sign"
	"github.com/mailru/easyjson"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type discardResponse struct {
	header http.Header
	status int
}

func (w *discardResponse) Header() http.Header         { return w.header }
func (w *discardResponse) Write(b []byte) (int, error) { return len(b), nil }
func (w *discardResponse) WriteHeader(code int)        { w.status = code }

type discardAuditor struct{}

func (discardAuditor) Publish(audit.Event) {}

func benchBatch() models.MetricsList {
	batch := make(models.MetricsList, 0, 39)
	for i := range 38 {
		value := float64(i)*123457 + 0.5
		batch = append(batch, models.Metrics{ID: fmt.Sprintf("HeapMetric%d", i), MType: models.Gauge, Value: &value})
	}
	delta := int64(5)

	return append(batch, models.Metrics{ID: "PollCount", MType: models.Counter, Delta: &delta})
}

// BenchmarkRouter измеряет полную обработку запроса сервером: middleware, разбор
// тела, запись или чтение в MemStorage и ответ. Сеть, лог и доставка аудита не
// учитываются.
//
//   - Updates, UpdatesGzip, UpdatesGzipSigned — пакет из 39 метрик: без сжатия,
//     с gzip, с gzip и проверкой подписи;
//   - UpdateJSON, UpdateJSONGzipSigned — одна метрика в JSON: без сжатия, с gzip и
//     проверкой подписи;
//   - UpdateURL — одна метрика в URL;
//   - ValueJSON, ValueURL — чтение одной метрики через JSON и через URL;
//   - Index, IndexGzip — HTML-страница со всеми метриками: без сжатия и с gzip.
func BenchmarkRouter(b *testing.B) {
	const key = "bench-key"

	batch, err := easyjson.Marshal(benchBatch())
	require.NoError(b, err)

	update := []byte(`{"id":"HeapMetric1","type":"gauge","value":12.5}`)
	value := []byte(`{"id":"HeapMetric1","type":"gauge"}`)

	benchmarks := []struct {
		name   string
		method string
		path   string
		body   []byte
		gzip   bool
		key    string
	}{
		{"Updates", http.MethodPost, "/updates/", batch, false, ""},
		{"UpdatesGzip", http.MethodPost, "/updates/", batch, true, ""},
		{"UpdatesGzipSigned", http.MethodPost, "/updates/", batch, true, key},
		{"UpdateJSON", http.MethodPost, "/update/", update, false, ""},
		{"UpdateJSONGzipSigned", http.MethodPost, "/update/", update, true, key},
		{"UpdateURL", http.MethodPost, "/update/gauge/HeapMetric1/12.5", nil, false, ""},
		{"ValueJSON", http.MethodPost, "/value/", value, false, ""},
		{"ValueURL", http.MethodGet, "/value/gauge/HeapMetric1", nil, false, ""},
		{"Index", http.MethodGet, "/", nil, false, ""},
		{"IndexGzip", http.MethodGet, "/", nil, true, ""},
	}

	for _, bm := range benchmarks {
		b.Run(bm.name, func(b *testing.B) {
			store := repository.NewMemStorage()
			require.NoError(b, store.UpdateBatch(b.Context(), benchBatch()))
			router := handler.NewRouter(store, store, zap.NewNop(), bm.key, discardAuditor{})

			body := bm.body
			if bm.gzip && body != nil {
				body, err = compress.Compress(body)
				require.NoError(b, err)
			}

			reader := bytes.NewReader(body)
			req, err := http.NewRequest(bm.method, bm.path, nil)
			require.NoError(b, err)
			req.RequestURI = bm.path
			req.RemoteAddr = "192.0.2.1:1234"
			if bm.key != "" {
				req.Header.Set(sign.Header, sign.Sum(bm.body, []byte(bm.key)))
			}

			rec := &discardResponse{header: make(http.Header)}

			b.ReportAllocs()
			for b.Loop() {
				reader.Reset(body)
				req.Body, req.ContentLength = io.NopCloser(reader), int64(len(body))
				if bm.gzip {
					req.Header.Set("Accept-Encoding", "gzip")
					if body != nil {
						req.Header.Set("Content-Encoding", "gzip")
					}
				}
				clear(rec.header)
				rec.status = 0

				router.ServeHTTP(rec, req)

				if rec.status != http.StatusOK {
					b.Fatalf("status %d", rec.status)
				}
			}
		})
	}
}
