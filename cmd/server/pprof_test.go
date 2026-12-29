package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Kusaykin/go-telemetry/internal/config"
	"github.com/Kusaykin/go-telemetry/internal/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func freeAddress(t *testing.T) string {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()

	return l.Addr().String()
}

func TestPprofHandler(t *testing.T) {
	tests := []struct {
		path string
		want int
	}{
		{"/debug/pprof/", http.StatusOK},
		{"/debug/pprof/allocs", http.StatusOK},
		{"/debug/pprof/heap", http.StatusOK},
		{"/debug/pprof/cmdline", http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			pprofHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))

			assert.Equal(t, tt.want, rec.Code)
		})
	}
}

func TestMainServerDoesNotExposePprof(t *testing.T) {
	cfg := config.Server{PprofAddress: "127.0.0.1:0"}
	srv := newServer(cfg, repository.NewMemStorage(), nil, zap.NewNop(), nil)

	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil))

	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestRunServesPprofUntilShutdown(t *testing.T) {
	cfg := config.Server{Address: "127.0.0.1:0", PprofAddress: freeAddress(t)}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- run(ctx, cfg, zap.NewNop()) }()

	url := "http://" + cfg.PprofAddress + "/debug/pprof/allocs"
	require.Eventually(t, func() bool {
		resp, err := http.Get(url)
		if err != nil {
			return false
		}
		resp.Body.Close()

		return resp.StatusCode == http.StatusOK
	}, 5*time.Second, 10*time.Millisecond)

	cancel()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("run не завершился после отмены контекста")
	}

	resp, err := http.Get(url)
	if err == nil {
		resp.Body.Close()
	}
	assert.Error(t, err, "после остановки сервера pprof должен быть закрыт")
}

func TestRunFailsOnBusyPprofAddress(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()

	cfg := config.Server{Address: "127.0.0.1:0", PprofAddress: l.Addr().String()}

	assert.ErrorContains(t, run(context.Background(), cfg, zap.NewNop()), "pprof server")
}
