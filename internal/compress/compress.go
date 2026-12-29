// Package compress сжимает и распаковывает gzip, переиспользуя память через пулы.
package compress

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"io"
	"sync"
)

var writerPool = sync.Pool{
	New: func() any {
		zw, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return zw
	},
}

// GetWriter возвращает gzip.Writer, который пишет в w. Его нужно закрыть, а затем
// вернуть через PutWriter.
func GetWriter(w io.Writer) *gzip.Writer {
	zw := writerPool.Get().(*gzip.Writer)
	zw.Reset(w)
	return zw
}

// PutWriter возвращает zw в пул. После этого использовать его нельзя.
func PutWriter(zw *gzip.Writer) {
	zw.Reset(io.Discard)
	writerPool.Put(zw)
}

// Reader распаковывает gzip. Создаётся через GetReader.
type Reader struct {
	zr  gzip.Reader
	src *bufio.Reader
}

// Read читает распакованные данные.
func (r *Reader) Read(p []byte) (int, error) { return r.zr.Read(p) }

// Close завершает распаковку. Исходный источник не закрывает и в пул Reader не возвращает.
func (r *Reader) Close() error { return r.zr.Close() }

var readerPool = sync.Pool{
	New: func() any {
		return &Reader{src: bufio.NewReader(nil)}
	},
}

// GetReader возвращает Reader для данных из src. Если src не начинается с заголовка
// gzip, возвращает ошибку. После работы Reader нужно вернуть через PutReader.
func GetReader(src io.Reader) (*Reader, error) {
	r := readerPool.Get().(*Reader)
	r.src.Reset(src)
	if err := r.zr.Reset(r.src); err != nil {
		PutReader(r)
		return nil, err
	}

	return r, nil
}

// PutReader возвращает r в пул. После этого читать из него нельзя.
func PutReader(r *Reader) {
	r.src.Reset(nil)
	readerPool.Put(r)
}

// Compress сжимает data целиком.
func Compress(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := GetWriter(&buf)
	defer PutWriter(zw)

	if _, err := zw.Write(data); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
