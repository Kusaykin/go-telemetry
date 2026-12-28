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
	o, err := NewFileObserver(path)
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
