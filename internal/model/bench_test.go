package models

import (
	"strconv"
	"testing"

	"github.com/mailru/easyjson"
	"github.com/stretchr/testify/require"
)

func benchBatch() MetricsList {
	batch := make(MetricsList, 0, 39)
	for i := range 38 {
		value := float64(i)*123457 + 0.5
		batch = append(batch, Metrics{ID: "HeapMetric" + strconv.Itoa(i), MType: Gauge, Value: &value})
	}
	delta := int64(1)

	return append(batch, Metrics{ID: "PollCount", MType: Counter, Delta: &delta})
}

// BenchmarkMetricsListMarshal измеряет сборку JSON из пакета в 39 метрик.
func BenchmarkMetricsListMarshal(b *testing.B) {
	batch := benchBatch()

	b.ReportAllocs()
	for b.Loop() {
		if _, err := easyjson.Marshal(batch); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkMetricsListUnmarshal измеряет разбор JSON с пакетом из 39 метрик в пустой
// список, без заранее заданной ёмкости.
func BenchmarkMetricsListUnmarshal(b *testing.B) {
	data, err := easyjson.Marshal(benchBatch())
	require.NoError(b, err)

	b.ReportAllocs()
	for b.Loop() {
		var batch MetricsList
		if err := easyjson.Unmarshal(data, &batch); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkCollapse измеряет проверку пакета из 39 метрик и его свёртку: последнее
// значение для каждого gauge и сумма для каждого counter.
func BenchmarkCollapse(b *testing.B) {
	batch := benchBatch()

	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := Collapse(batch); err != nil {
			b.Fatal(err)
		}
	}
}
