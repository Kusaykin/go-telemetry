package handler

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	models "github.com/Kusaykin/go-telemetry/internal/model"
)

// Value обрабатывает GET /value/{type}/{name} и отдаёт значение метрики текстом.
//
// Ответы: 200; 404 — метрики нет или тип неизвестен; 500 — ошибка хранилища.
func (h *Handler) Value(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")

	var value string

	switch chi.URLParam(r, "type") {
	case models.Gauge:
		gauge, ok, err := h.store.Gauge(r.Context(), name)
		if err != nil {
			h.storageError(w, r, err)
			return
		}
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		value = models.FormatGauge(gauge)
	case models.Counter:
		counter, ok, err := h.store.Counter(r.Context(), name)
		if err != nil {
			h.storageError(w, r, err)
			return
		}
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		value = models.FormatCounter(counter)
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	if _, err := w.Write([]byte(value)); err != nil {
		return
	}
}

// ValueJSON обрабатывает POST /value/: по id и type из JSON возвращает метрику со
// значением.
//
// Ответы: 200; 400 — некорректный JSON; 404 — метрики нет или тип неизвестен; 413 —
// тело больше 4 КБ; 500 — ошибка хранилища.
func (h *Handler) ValueJSON(w http.ResponseWriter, r *http.Request) {
	req, err := decodeMetric(w, r)
	if err != nil {
		w.WriteHeader(decodeStatus(err))
		return
	}

	m := models.Metrics{ID: req.ID, MType: req.MType}

	switch req.MType {
	case models.Gauge:
		gauge, ok, err := h.store.Gauge(r.Context(), req.ID)
		if err != nil {
			h.storageError(w, r, err)
			return
		}
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		m.Value = &gauge
	case models.Counter:
		counter, ok, err := h.store.Counter(r.Context(), req.ID)
		if err != nil {
			h.storageError(w, r, err)
			return
		}
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		m.Delta = &counter
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}

	writeJSON(w, m)
}
