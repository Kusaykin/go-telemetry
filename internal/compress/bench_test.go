package compress_test

import (
	"bytes"
	"testing"

	"github.com/Kusaykin/go-telemetry/internal/compress"
)

// BenchmarkCompress измеряет сжатие gzip пакета метрик (около 2 КБ JSON), как при
// отправке отчёта агентом.
func BenchmarkCompress(b *testing.B) {
	data := bytes.Repeat([]byte(`{"id":"HeapAlloc","type":"gauge","value":123457.5},`), 39)

	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		if _, err := compress.Compress(data); err != nil {
			b.Fatal(err)
		}
	}
}
