package repository

import (
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	models "github.com/Kusaykin/go-telemetry/internal/model"
)

func benchBatch() []models.Metrics {
	batch := make([]models.Metrics, 0, 39)
	for i := range 38 {
		batch = append(batch, gaugeMetric("HeapMetric"+strconv.Itoa(i), float64(i)*123457+0.5))
	}

	return append(batch, counterMetric("PollCount", 1))
}

// BenchmarkMemStorageUpdateBatch измеряет запись пакета из 39 метрик в хранилище в
// памяти вместе с проверкой и свёрткой.
func BenchmarkMemStorageUpdateBatch(b *testing.B) {
	s := NewMemStorage()
	batch := benchBatch()

	b.ReportAllocs()
	for b.Loop() {
		if err := s.UpdateBatch(b.Context(), batch); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkMemStorageSnapshot измеряет получение отсортированного списка всех метрик
// из хранилища в памяти.
func BenchmarkMemStorageSnapshot(b *testing.B) {
	s := NewMemStorage()
	require.NoError(b, s.UpdateBatch(b.Context(), benchBatch()))

	b.ReportAllocs()
	for b.Loop() {
		s.Snapshot()
	}
}

// BenchmarkFileStorageSave измеряет сохранение 39 метрик на диск: сборку JSON, запись
// во временный файл с Sync и переименование.
func BenchmarkFileStorageSave(b *testing.B) {
	s, err := NewFileStorage(filepath.Join(b.TempDir(), "metrics.json"), periodicInterval, false, zap.NewNop())
	require.NoError(b, err)
	require.NoError(b, s.UpdateBatch(b.Context(), benchBatch()))

	b.ReportAllocs()
	for b.Loop() {
		if err := s.Save(); err != nil {
			b.Fatal(err)
		}
	}
}
