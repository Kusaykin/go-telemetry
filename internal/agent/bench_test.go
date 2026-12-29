package agent

import "testing"

// BenchmarkCollectorPoll измеряет один сбор метрик агентом: чтение runtime.MemStats
// и заполнение карты gauge.
func BenchmarkCollectorPoll(b *testing.B) {
	c := NewCollector()

	b.ReportAllocs()
	for b.Loop() {
		c.Poll()
	}
}

// BenchmarkCollectorTakeSnapshot измеряет подготовку отчёта агента: копирование
// собранных метрик в список для отправки.
func BenchmarkCollectorTakeSnapshot(b *testing.B) {
	c := NewCollector()
	c.Poll()

	b.ReportAllocs()
	for b.Loop() {
		c.TakeSnapshot()
	}
}
