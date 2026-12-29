package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
)

// FileObserver дописывает события в конец файла, по одному JSON на строку.
type FileObserver struct {
	file *os.File

	mu   sync.Mutex
	torn bool
}

// NewFileObserver открывает файл path на дозапись, а если его нет — создаёт с правами
// mode. Права существующего файла не меняются.
func NewFileObserver(path string, mode os.FileMode) (*FileObserver, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, mode)
	if err != nil {
		return nil, fmt.Errorf("open audit file: %w", err)
	}

	torn, err := lastLineTorn(file)
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("read audit file %s: %w", path, err)
	}

	return &FileObserver{file: file, torn: torn}, nil
}

func lastLineTorn(file *os.File) (bool, error) {
	info, err := file.Stat()
	if err != nil {
		return false, err
	}

	if !info.Mode().IsRegular() || info.Size() == 0 {
		return false, nil
	}

	last := make([]byte, 1)
	if _, err := file.ReadAt(last, info.Size()-1); err != nil {
		return false, err
	}

	return last[0] != '\n', nil
}

// Notify записывает событие отдельной строкой. Если прошлая запись оборвалась,
// начинает с новой строки. Notify можно вызывать из нескольких горутин.
func (o *FileObserver) Notify(_ context.Context, e Event) error {
	line, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("marshal audit event: %w", err)
	}

	line = append(line, '\n')

	o.mu.Lock()
	defer o.mu.Unlock()

	if o.torn {
		line = append([]byte{'\n'}, line...)
	}

	n, err := o.file.Write(line)
	if n > 0 {
		o.torn = line[n-1] != '\n'
	}

	if err != nil {
		return fmt.Errorf("write audit event: %w", err)
	}

	return nil
}

// Stat возвращает сведения об открытом файле, даже если путь к нему изменился.
func (o *FileObserver) Stat() (os.FileInfo, error) {
	return o.file.Stat()
}

// Close закрывает файл.
func (o *FileObserver) Close() error {
	return o.file.Close()
}
