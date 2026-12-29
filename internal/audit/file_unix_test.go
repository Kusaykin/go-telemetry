//go:build unix

package audit

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFileObserverRecoversAfterPartialWrite(t *testing.T) {
	const line = `{"ts":1,"metrics":["Alloc"],"ip_address":"192.168.0.42"}` + "\n"

	path := filepath.Join(t.TempDir(), "audit.log")
	o, err := NewFileObserver(path, 0o600)
	require.NoError(t, err)
	defer o.Close()

	signal.Ignore(syscall.SIGXFSZ)
	defer signal.Reset(syscall.SIGXFSZ)

	var old syscall.Rlimit
	require.NoError(t, syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old))
	limited := old
	limited.Cur = uint64(len(line)) + 10
	require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limited))

	errFull := o.Notify(context.Background(), event(1))
	errPartial := o.Notify(context.Background(), event(1))
	errNothing := o.Notify(context.Background(), event(1))
	require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &old))

	require.NoError(t, errFull)
	require.Error(t, errPartial)
	require.Error(t, errNothing)
	require.NoError(t, o.Notify(context.Background(), event(1)))

	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, line+line[:10]+"\n"+line, string(got))
}

func TestFileObserverMode(t *testing.T) {
	defer syscall.Umask(syscall.Umask(0))

	tests := []struct {
		name     string
		existing os.FileMode
		mode     os.FileMode
		want     os.FileMode
	}{
		{"новый файл, доступ только владельцу", 0, 0o600, 0o600},
		{"новый файл, чтение группой", 0, 0o640, 0o640},
		{"права существующего файла не меняются", 0o644, 0o600, 0o644},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "audit.log")
			if tt.existing != 0 {
				require.NoError(t, os.WriteFile(path, nil, tt.existing))
			}

			o, err := NewFileObserver(path, tt.mode)
			require.NoError(t, err)
			defer o.Close()

			info, err := o.Stat()
			require.NoError(t, err)
			assert.Equal(t, tt.want, info.Mode().Perm())
		})
	}
}
