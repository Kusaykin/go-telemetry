// Package middleware содержит HTTP-middleware сервера: логирование, сжатие и подпись.
package middleware

import (
	"net/http"
	"time"

	"github.com/Kusaykin/go-telemetry/internal/logger"
	"go.uber.org/zap"
)

const (
	maxLogURI    = 2048
	maxLogMethod = 32
)

type responseWriter struct {
	http.ResponseWriter
	status      int
	size        int
	wroteHeader bool
}

func (w *responseWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *responseWriter) Write(b []byte) (int, error) {
	w.wroteHeader = true
	n, err := w.ResponseWriter.Write(b)
	w.size += n

	return n, err
}

// Logging пишет в log адрес, метод, длительность, статус и размер ответа каждого запроса.
// Слишком длинные адрес и метод обрезаются.
func Logging(log *zap.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rw := &responseWriter{ResponseWriter: w, status: http.StatusOK}

			next.ServeHTTP(rw, r)

			log.Info("request",
				zap.String("uri", logger.Truncate(r.RequestURI, maxLogURI)),
				zap.String("method", logger.Truncate(r.Method, maxLogMethod)),
				zap.Duration("duration", time.Since(start)),
				zap.Int("status", rw.status),
				zap.Int("size", rw.size),
			)
		})
	}
}
