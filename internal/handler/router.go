// Package handler содержит HTTP-обработчики сервера метрик.
//
// Маршруты, которые регистрирует NewRouter:
//
//	POST /update/{type}/{name}/{value}  обновить метрику, значение в URL
//	POST /update/                       обновить метрику, JSON
//	POST /updates/                      обновить пакет метрик, JSON
//	GET  /value/{type}/{name}           значение метрики текстом
//	POST /value/                        значение метрики, JSON
//	GET  /                              HTML-страница со всеми метриками
//	GET  /ping                          проверка хранилища
//
// Тип метрики — gauge (новое значение заменяет старое) или counter (новое значение
// прибавляется к старому).
package handler

import (
	"net/http"

	"github.com/Kusaykin/go-telemetry/internal/middleware"
	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"
)

// NewRouter собирает маршруты сервера вместе с логированием, сжатием gzip и подписью.
//
// Если key не пустой, ответы подписываются, а запросы на изменение метрик без верной
// подписи в заголовке HashSHA256 отклоняются с 400. Если db или auditor равен nil,
// проверка хранилища или аудит отключены.
func NewRouter(s Storage, db Pinger, log *zap.Logger, key string, auditor Auditor) http.Handler {
	h := New(s, db, log, auditor)

	signResponse, verifyRequest := passThrough, passThrough
	if key != "" {
		k := []byte(key)
		signResponse, verifyRequest = middleware.SignResponse(k), middleware.VerifyRequest(k, maxBatchBodySize)
	}

	r := chi.NewRouter()

	r.Use(middleware.Logging(log))
	r.Use(middleware.Gzip)
	r.Use(signResponse)

	r.Get("/", h.Index)
	r.Get("/ping", h.Ping)

	r.Group(func(r chi.Router) {
		r.Use(verifyRequest)

		r.Post("/update", h.UpdateJSON)
		r.Post("/update/", h.UpdateJSON)
		r.Post("/update/{type}/{name}/{value}", h.Update)
		r.Post("/update/{type}/{name}/", h.Update)
		r.Post("/updates/", h.Updates)
	})

	r.Route("/value", func(r chi.Router) {
		r.Post("/", h.ValueJSON)
		r.Get("/{type}/{name}", h.Value)
	})

	return r
}

func passThrough(next http.Handler) http.Handler {
	return next
}
