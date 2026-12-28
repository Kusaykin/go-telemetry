package handler

import (
	"context"

	"go.uber.org/zap"

	models "github.com/Kusaykin/go-telemetry/internal/model"
)

// Storage хранит метрики. Реализации должны быть безопасны для параллельного вызова.
// При переполнении счётчика методы обновления возвращают models.ErrCounterOverflow.
type Storage interface {
	// UpdateGauge заменяет значение gauge.
	UpdateGauge(ctx context.Context, name string, value float64) error
	// UpdateCounter прибавляет delta к counter и возвращает новое значение.
	UpdateCounter(ctx context.Context, name string, delta int64) (int64, error)
	// UpdateBatch сохраняет пакет целиком или, при ошибке, не сохраняет ничего. Для
	// некорректной метрики возвращает *models.InvalidMetricError.
	UpdateBatch(ctx context.Context, metrics []models.Metrics) error
	// Gauge возвращает значение gauge и false, если такой метрики нет.
	Gauge(ctx context.Context, name string) (float64, bool, error)
	// Counter возвращает значение counter и false, если такой метрики нет.
	Counter(ctx context.Context, name string) (int64, bool, error)
	// Gauges возвращает все gauge по именам.
	Gauges(ctx context.Context) (map[string]float64, error)
	// Counters возвращает все counter по именам.
	Counters(ctx context.Context) (map[string]int64, error)
}

// Handler обрабатывает HTTP-запросы к метрикам. Готовый набор маршрутов собирает NewRouter.
type Handler struct {
	store   Storage
	db      Pinger
	log     *zap.Logger
	auditor Auditor
}

// New создаёт Handler. Если db равен nil, Ping всегда отвечает 200; если auditor равен
// nil, аудит отключён.
func New(store Storage, db Pinger, log *zap.Logger, auditor Auditor) *Handler {
	return &Handler{store: store, db: db, log: log, auditor: auditor}
}
