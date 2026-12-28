// Package bufpool переиспользует буферы для чтения тел запросов.
package bufpool

import (
	"bytes"
	"sync"
)

const maxPooledSize = 64 << 10

var pool = sync.Pool{
	New: func() any { return new(bytes.Buffer) },
}

// Get возвращает пустой буфер. После работы его нужно вернуть через Put.
func Get() *bytes.Buffer {
	return pool.Get().(*bytes.Buffer)
}

// Put возвращает буфер в пул. После этого нельзя использовать ни буфер, ни срез,
// полученный из Bytes. Буферы больше 64 КБ в пул не попадают.
func Put(buf *bytes.Buffer) {
	if buf.Cap() > maxPooledSize {
		return
	}

	buf.Reset()
	pool.Put(buf)
}
