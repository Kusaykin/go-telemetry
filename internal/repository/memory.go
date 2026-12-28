// Package repository хранит метрики в памяти, файле или PostgreSQL.
package repository

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"

	models "github.com/Kusaykin/go-telemetry/internal/model"
)

// MemStorage хранит метрики в памяти. Методы безопасны для параллельного вызова.
type MemStorage struct {
	mu       sync.Mutex
	gauges   map[string]float64
	counters map[string]int64
}

// NewMemStorage создаёт пустое хранилище.
func NewMemStorage() *MemStorage {
	return &MemStorage{
		gauges:   make(map[string]float64),
		counters: make(map[string]int64),
	}
}

// UpdateGauge заменяет значение gauge. Ошибку не возвращает.
func (m *MemStorage) UpdateGauge(_ context.Context, name string, value float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.gauges[name] = value

	return nil
}

// UpdateCounter прибавляет delta к counter и возвращает новое значение. При
// переполнении возвращает models.ErrCounterOverflow и ничего не меняет.
func (m *MemStorage) UpdateCounter(_ context.Context, name string, delta int64) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	value, err := models.AddDelta(m.counters[name], delta)
	if err != nil {
		return 0, fmt.Errorf("update counter %s: %w", name, err)
	}

	m.counters[name] = value

	return value, nil
}

// UpdateBatch сохраняет пакет метрик целиком или, при ошибке, не сохраняет ничего.
func (m *MemStorage) UpdateBatch(_ context.Context, metrics []models.Metrics) error {
	gauges, deltas, err := models.Collapse(metrics)
	if err != nil {
		return fmt.Errorf("update batch: %w", err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	counters := make(map[string]int64, len(deltas))
	for name, delta := range deltas {
		value, err := models.AddDelta(m.counters[name], delta)
		if err != nil {
			return fmt.Errorf("update batch: counter %s: %w", name, err)
		}
		counters[name] = value
	}

	maps.Copy(m.gauges, gauges)
	maps.Copy(m.counters, counters)

	return nil
}

// Gauge возвращает значение gauge и false, если такой метрики нет.
func (m *MemStorage) Gauge(_ context.Context, name string) (float64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	value, ok := m.gauges[name]

	return value, ok, nil
}

// Counter возвращает значение counter и false, если такой метрики нет.
func (m *MemStorage) Counter(_ context.Context, name string) (int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	delta, ok := m.counters[name]

	return delta, ok, nil
}

// Gauges возвращает копию всех gauge по именам.
func (m *MemStorage) Gauges(context.Context) (map[string]float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	return maps.Clone(m.gauges), nil
}

// Counters возвращает копию всех counter по именам.
func (m *MemStorage) Counters(context.Context) (map[string]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	return maps.Clone(m.counters), nil
}

// PingContext всегда возвращает nil: память доступна всегда.
func (m *MemStorage) PingContext(context.Context) error {
	return nil
}

// Snapshot возвращает все метрики, отсортированные по типу и имени.
func (m *MemStorage) Snapshot() []models.Metrics {
	m.mu.Lock()
	defer m.mu.Unlock()

	metrics := make([]models.Metrics, 0, len(m.gauges)+len(m.counters))

	for name, value := range m.gauges {
		metrics = append(metrics, models.Metrics{ID: name, MType: models.Gauge, Value: &value})
	}

	for name, delta := range m.counters {
		metrics = append(metrics, models.Metrics{ID: name, MType: models.Counter, Delta: &delta})
	}

	slices.SortFunc(metrics, func(a, b models.Metrics) int {
		return cmp.Or(cmp.Compare(a.MType, b.MType), cmp.Compare(a.ID, b.ID))
	})

	return metrics
}

func (m *MemStorage) restore(metrics []models.Metrics) error {
	gauges := make(map[string]float64)
	counters := make(map[string]int64)

	for _, metric := range metrics {
		if err := metric.Validate(); err != nil {
			return err
		}

		switch metric.MType {
		case models.Gauge:
			gauges[metric.ID] = *metric.Value
		case models.Counter:
			counters[metric.ID] = *metric.Delta
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.gauges = gauges
	m.counters = counters

	return nil
}
