package bufpool

import (
	"bytes"
	"sync"
)

const maxPooledSize = 64 << 10

var pool = sync.Pool{
	New: func() any { return new(bytes.Buffer) },
}

func Get() *bytes.Buffer {
	return pool.Get().(*bytes.Buffer)
}

func Put(buf *bytes.Buffer) {
	if buf.Cap() > maxPooledSize {
		return
	}

	buf.Reset()
	pool.Put(buf)
}
