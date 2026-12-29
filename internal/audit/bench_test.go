package audit

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func benchEvent() Event {
	names := make([]string, 39)
	for i := range names {
		names[i] = "HeapMetric"
	}

	return Event{TS: 1, Metrics: names, IPAddress: "192.0.2.1"}
}

// BenchmarkEnqueue измеряет постановку события аудита в очередь приёмника — эту
// работу выполняет обработчик запроса. Очередь сразу освобождается, поэтому отказы
// из-за переполнения не измеряются.
func BenchmarkEnqueue(b *testing.B) {
	s := &subscription{queue: make(chan Event, 1)}
	e := benchEvent()

	b.ReportAllocs()
	for b.Loop() {
		size := e.size()
		if !s.enqueue(e, size, maxQueueBytes) {
			b.Fatal("событие отброшено")
		}
		<-s.queue
		s.release(size)
	}
}

// BenchmarkFileObserverNotify измеряет запись одного события аудита в файл:
// сборку JSON и дозапись строки. В событии 39 имён метрик.
func BenchmarkFileObserverNotify(b *testing.B) {
	o, err := NewFileObserver(filepath.Join(b.TempDir(), "audit.log"), 0o600)
	require.NoError(b, err)
	defer o.Close()

	e := benchEvent()

	b.ReportAllocs()
	for b.Loop() {
		if err := o.Notify(context.Background(), e); err != nil {
			b.Fatal(err)
		}
	}
}
