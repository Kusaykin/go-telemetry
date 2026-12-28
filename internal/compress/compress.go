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

func GetWriter(w io.Writer) *gzip.Writer {
	zw := writerPool.Get().(*gzip.Writer)
	zw.Reset(w)
	return zw
}

func PutWriter(zw *gzip.Writer) {
	zw.Reset(io.Discard)
	writerPool.Put(zw)
}

type Reader struct {
	zr  gzip.Reader
	src *bufio.Reader
}

func (r *Reader) Read(p []byte) (int, error) { return r.zr.Read(p) }

func (r *Reader) Close() error { return r.zr.Close() }

var readerPool = sync.Pool{
	New: func() any {
		return &Reader{src: bufio.NewReader(nil)}
	},
}

func GetReader(src io.Reader) (*Reader, error) {
	r := readerPool.Get().(*Reader)
	r.src.Reset(src)
	if err := r.zr.Reset(r.src); err != nil {
		PutReader(r)
		return nil, err
	}

	return r, nil
}

func PutReader(r *Reader) {
	r.src.Reset(nil)
	readerPool.Put(r)
}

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
