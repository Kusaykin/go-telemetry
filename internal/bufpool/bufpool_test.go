package bufpool

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGetReturnsEmptyBuffer(t *testing.T) {
	for range 100 {
		buf := Get()
		assert.Zero(t, buf.Len())

		buf.WriteString("данные прошлого запроса")
		Put(buf)
	}
}

func TestPutDropsLargeBuffer(t *testing.T) {
	buf := Get()
	buf.Grow(maxPooledSize + 1)
	buf.WriteByte('x')
	Put(buf)

	assert.Equal(t, 1, buf.Len(), "большой буфер не сбрасывается, потому что в пул не попал")
}
