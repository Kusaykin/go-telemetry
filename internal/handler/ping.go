package handler

import (
	"context"
	"net/http"
	"time"

	"go.uber.org/zap"
)

const pingTimeout = time.Second

// Pinger проверяет доступность хранилища.
type Pinger interface {
	// PingContext возвращает ошибку, если хранилище недоступно.
	PingContext(ctx context.Context) error
}

// Ping обрабатывает GET /ping и проверяет хранилище, ожидая его не больше секунды.
//
// Ответы: 200 — хранилище доступно или проверять нечего; 500 — недоступно.
func (h *Handler) Ping(w http.ResponseWriter, r *http.Request) {
	if h.db == nil {
		w.WriteHeader(http.StatusOK)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), pingTimeout)
	defer cancel()

	if err := h.db.PingContext(ctx); err != nil {
		h.log.Warn("db ping failed", zap.Error(err))
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}
