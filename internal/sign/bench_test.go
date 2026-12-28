package sign

import (
	"bytes"
	"testing"
)

var (
	benchData = bytes.Repeat([]byte(`{"id":"HeapAlloc","type":"gauge","value":123457.5},`), 39)
	benchKey  = []byte("bench-key")
)

// BenchmarkSum измеряет подпись HMAC-SHA256 для пакета метрик (около 2 КБ JSON).
func BenchmarkSum(b *testing.B) {
	b.ReportAllocs()
	b.SetBytes(int64(len(benchData)))
	for b.Loop() {
		Sum(benchData, benchKey)
	}
}

// BenchmarkVerify измеряет проверку подписи HMAC-SHA256 для пакета метрик (около
// 2 КБ JSON).
func BenchmarkVerify(b *testing.B) {
	sum := Sum(benchData, benchKey)

	b.ReportAllocs()
	b.SetBytes(int64(len(benchData)))
	for b.Loop() {
		if !Verify(benchData, benchKey, sum) {
			b.Fatal("подпись не совпала")
		}
	}
}
