package handler

import (
	"errors"
	"net/http"
	"strings"

	models "github.com/Kusaykin/go-telemetry/internal/model"
	"go.uber.org/zap"
)

// Updates обрабатывает POST /updates/: сохраняет пакет метрик из JSON-массива целиком.
// Если хотя бы одна метрика некорректна, не сохраняется ни одна.
//
// Ответы: 200 и пустой объект {}; 400 — некорректный JSON или метрика либо переполнение
// счётчика; 413 — тело больше 1 МБ; 500 — ошибка хранилища.
func (h *Handler) Updates(w http.ResponseWriter, r *http.Request) {
	metrics, err := decodeMetrics(w, r)
	if err != nil {
		status := decodeStatus(err)
		h.log.Warn("updates: batch rejected", zap.Int("status", status), zap.String("error", truncate(err.Error())))
		w.WriteHeader(status)
		return
	}

	if err := h.store.UpdateBatch(r.Context(), metrics); err != nil {
		var invalid *models.InvalidMetricError
		if errors.As(err, &invalid) {
			h.log.Warn("updates: batch rejected",
				zap.Int("status", http.StatusBadRequest),
				zap.String("error", truncate(err.Error())),
				zap.Int("index", invalid.Index),
				zap.String("id", truncate(invalid.Metric.ID)),
				zap.String("type", truncate(invalid.Metric.MType)),
			)
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		h.storageError(w, r, err)
		return
	}

	h.audit(r, uniqueNames(metrics)...)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("{}"))
}

const maxLogField = 256

func truncate(s string) string {
	if len(s) <= maxLogField {
		return s
	}

	return strings.ToValidUTF8(s[:maxLogField], "") + "…"
}
