package audit

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFileObserver(t *testing.T) {
	const (
		line1 = `{"ts":1,"metrics":["Alloc","Frees"],"ip_address":"192.168.0.42"}` + "\n"
		line2 = `{"ts":2,"metrics":["PollCount"],"ip_address":"::1"}` + "\n"
	)

	tests := []struct {
		name     string
		existing string
		want     string
	}{
		{"новый файл", "", line1 + line2},
		{"дозапись в конец", "old\n", "old\n" + line1 + line2},
		{"последняя строка без перевода", "old", "old\n" + line1 + line2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "audit.log")
			if tt.existing != "" {
				require.NoError(t, os.WriteFile(path, []byte(tt.existing), 0o644))
			}

			o, err := NewFileObserver(path, 0o600)
			require.NoError(t, err)
			require.NoError(t, o.Notify(context.Background(), Event{TS: 1, Metrics: []string{"Alloc", "Frees"}, IPAddress: "192.168.0.42"}))
			require.NoError(t, o.Notify(context.Background(), Event{TS: 2, Metrics: []string{"PollCount"}, IPAddress: "::1"}))
			require.NoError(t, o.Close())

			got, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(got))
		})
	}
}

func TestFileObserverConcurrentNotify(t *testing.T) {
	const (
		line       = `{"ts":1,"metrics":["Alloc"],"ip_address":"192.168.0.42"}` + "\n"
		goroutines = 16
		events     = 100
	)

	path := filepath.Join(t.TempDir(), "audit.log")
	require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))

	o, err := NewFileObserver(path, 0o600)
	require.NoError(t, err)

	var wg sync.WaitGroup
	for range goroutines {
		wg.Go(func() {
			for range events {
				assert.NoError(t, o.Notify(context.Background(), event(1)))
			}
		})
	}
	wg.Wait()
	require.NoError(t, o.Close())

	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.True(t, string(got) == "old\n"+strings.Repeat(line, goroutines*events), "строки не должны теряться и перемешиваться")
}

func TestFileObserverErrors(t *testing.T) {
	dir := t.TempDir()

	for name, path := range map[string]string{
		"каталог вместо файла": dir,
		"каталога нет":         filepath.Join(dir, "missing", "audit.log"),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := NewFileObserver(path, 0o600)

			assert.ErrorContains(t, err, "open audit file")
		})
	}
}

func TestFileObserverWriteError(t *testing.T) {
	o, err := NewFileObserver(filepath.Join(t.TempDir(), "audit.log"), 0o600)
	require.NoError(t, err)
	require.NoError(t, o.Close())

	assert.ErrorIs(t, o.Notify(context.Background(), event(1)), os.ErrClosed)
}
