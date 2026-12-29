package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kusaykin/go-telemetry/internal/audit"
	"github.com/Kusaykin/go-telemetry/internal/config"
	"github.com/Kusaykin/go-telemetry/internal/handler"
	"github.com/Kusaykin/go-telemetry/internal/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestNewServer(t *testing.T) {
	srv := newServer(config.Server{Address: "127.0.0.1:9090"}, repository.NewMemStorage(), nil, zap.NewNop(), nil)

	assert.Equal(t, "127.0.0.1:9090", srv.Addr)
	assert.NotNil(t, srv.Handler)
}

func TestLogStartup(t *testing.T) {
	const dsn = "postgres://127.0.0.1:1/metrics"

	file := config.DefaultServer()

	memory := config.DefaultServer()
	memory.FileStoragePath = ""

	pgDefaults := config.DefaultServer()
	pgDefaults.DatabaseDSN = dsn

	pgRestore := pgDefaults
	pgRestore.Restore = true

	pgPath := pgDefaults
	pgPath.FileStoragePath = "other.json"

	tests := []struct {
		name       string
		cfg        config.Server
		wantFields bool
		wantWarn   bool
	}{
		{"файл: параметры файла в логе", file, true, false},
		{"память: без параметров файла", memory, false, false},
		{"postgres с параметрами по умолчанию: без предупреждения", pgDefaults, false, false},
		{"postgres и -r: предупреждение", pgRestore, false, true},
		{"postgres и -f: предупреждение", pgPath, false, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zapcore.InfoLevel)

			logStartup(tt.cfg, zap.New(core))

			started := logs.FilterMessage("starting server").All()
			require.Len(t, started, 1)
			_, hasPath := started[0].ContextMap()["file_storage_path"]
			assert.Equal(t, tt.wantFields, hasPath)

			warns := logs.FilterLevelExact(zapcore.WarnLevel).Len()
			assert.Equal(t, tt.wantWarn, warns == 1)
		})
	}
}

func startServer(t *testing.T, store handler.Storage) string {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	srv := newServer(config.DefaultServer(), store, nil, zap.NewNop(), nil)
	go srv.Serve(l)

	t.Cleanup(func() {
		assert.NoError(t, srv.Shutdown(context.Background()))
	})

	return "http://" + l.Addr().String()
}

func post(t *testing.T, url string) int {
	t.Helper()

	resp, err := http.Post(url, "text/plain", nil)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	return resp.StatusCode
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()

	resp, err := http.Get(url)
	require.NoError(t, err)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	return resp.StatusCode, string(body)
}

func TestServerStoresMetrics(t *testing.T) {
	base := startServer(t, repository.NewMemStorage())

	require.Equal(t, http.StatusOK, post(t, base+"/update/counter/PollCount/5"))
	require.Equal(t, http.StatusOK, post(t, base+"/update/counter/PollCount/10"))
	require.Equal(t, http.StatusOK, post(t, base+"/update/gauge/Alloc/12.5"))

	status, body := get(t, base+"/value/counter/PollCount")
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, "15", body)

	status, body = get(t, base+"/value/gauge/Alloc")
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, "12.5", body)
}

func TestServerServesIndex(t *testing.T) {
	base := startServer(t, repository.NewMemStorage())

	require.Equal(t, http.StatusOK, post(t, base+"/update/gauge/Alloc/12.5"))

	status, body := get(t, base+"/")
	assert.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, "Alloc")
}

func TestServerRejectsUnknownMetric(t *testing.T) {
	base := startServer(t, repository.NewMemStorage())

	assert.Equal(t, http.StatusBadRequest, post(t, base+"/update/unknown/Alloc/12.5"))

	status, _ := get(t, base+"/value/gauge/Missing")
	assert.Equal(t, http.StatusNotFound, status)
}

func TestServerRestoresSavedMetrics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metrics.json")

	saving, err := repository.NewFileStorage(path, 0, false, zap.NewNop())
	require.NoError(t, err)

	base := startServer(t, saving)
	require.Equal(t, http.StatusOK, post(t, base+"/update/counter/PollCount/5"))
	require.Equal(t, http.StatusOK, post(t, base+"/update/gauge/Alloc/12.5"))

	restored, err := repository.NewFileStorage(path, time.Hour, true, zap.NewNop())
	require.NoError(t, err)

	base = startServer(t, restored)

	status, body := get(t, base+"/value/counter/PollCount")
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, "5", body)

	status, body = get(t, base+"/value/gauge/Alloc")
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, "12.5", body)

	require.Equal(t, http.StatusOK, post(t, base+"/update/counter/PollCount/10"))
	_, body = get(t, base+"/value/counter/PollCount")
	assert.Equal(t, "15", body, "восстановленный counter продолжает накапливаться")
}

func TestRunFailsOnCorruptedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metrics.json")
	require.NoError(t, os.WriteFile(path, []byte(`[{"id":`), 0o644))

	err := run(context.Background(), config.Server{Address: "127.0.0.1:0", FileStoragePath: path, Restore: true}, zap.NewNop())
	assert.Error(t, err)
}

func TestRunFailsOnUnreachableDatabase(t *testing.T) {
	cfg := config.Server{
		Address:     "127.0.0.1:0",
		DatabaseDSN: "postgres://127.0.0.1:1/metrics?sslmode=disable&connect_timeout=1",
	}

	err := run(context.Background(), cfg, zap.NewNop())

	require.Error(t, err)
	assert.ErrorContains(t, err, "connect postgres")
}

func TestRunFailsOnBusyAddress(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })

	cfg := config.Server{Address: l.Addr().String(), StoreInterval: time.Hour}

	err = run(context.Background(), cfg, zap.NewNop())
	assert.Error(t, err)
}

func TestRunSavesOnShutdown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metrics.json")
	cfg := config.Server{Address: freeAddress(t), StoreInterval: time.Hour, FileStoragePath: path}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- run(ctx, cfg, zap.NewNop()) }()

	require.Eventually(t, func() bool {
		resp, err := http.Post("http://"+cfg.Address+"/update/gauge/Alloc/12.5", "text/plain", nil)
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

	data, err := os.ReadFile(path)
	require.NoError(t, err, "при завершении метрики должны сохраняться в файл")
	assert.JSONEq(t, `[{"id":"Alloc","type":"gauge","value":12.5}]`, string(data))
}

func TestRunWithoutUpdatesKeepsSavedMetrics(t *testing.T) {
	const saved = `[{"id":"Alloc","type":"gauge","value":1}]`

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	busy := l.Addr().String()

	tests := []struct {
		name    string
		cfg     config.Server
		wantErr bool
	}{
		{"обычная остановка", config.Server{Address: "127.0.0.1:0"}, false},
		{"занят основной порт", config.Server{Address: busy}, true},
		{"занят порт pprof", config.Server{Address: "127.0.0.1:0", PprofAddress: busy}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "metrics.json")
			require.NoError(t, os.WriteFile(path, []byte(saved), 0o644))

			cfg := tt.cfg
			cfg.StoreInterval, cfg.FileStoragePath = time.Hour, path

			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()

			err := run(ctx, cfg, zap.NewNop())
			assert.Equal(t, tt.wantErr, err != nil, "%v", err)

			data, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, saved, string(data))
		})
	}
}

func TestInflightWaitsForRunningHandlers(t *testing.T) {
	var handlers inflight

	started := make(chan struct{})
	release := make(chan struct{})
	h := handlers.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	}))

	go h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/updates/", nil))
	<-started

	waited := make(chan struct{})
	go func() {
		handlers.wait()
		close(waited)
	}()

	select {
	case <-waited:
		t.Fatal("wait вернулся раньше завершения обработчика")
	case <-time.After(50 * time.Millisecond):
	}

	close(release)

	select {
	case <-waited:
	case <-time.After(time.Second):
		t.Fatal("wait не дождался завершения обработчика")
	}
}

func TestRunKeepsMetricsWhenAuditFileFails(t *testing.T) {
	const saved = `[{"id":"Alloc","type":"gauge","value":1}]`

	dir := t.TempDir()
	path := filepath.Join(dir, "metrics.json")
	require.NoError(t, os.WriteFile(path, []byte(saved), 0o644))

	cfg := config.Server{Address: "127.0.0.1:0", StoreInterval: time.Hour, FileStoragePath: path, AuditFile: dir, AuditFileMode: config.DefaultAuditFileMode}

	require.ErrorContains(t, run(context.Background(), cfg, zap.NewNop()), "open audit file")

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, saved, string(data), "ошибка аудита не должна затирать сохранённые метрики")
}

func TestOpenAuditDeliversToFileAndURL(t *testing.T) {
	bodies := make(chan string, 1)
	receiver := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		bodies <- string(body)
	}))
	defer receiver.Close()

	path := filepath.Join(t.TempDir(), "audit.log")
	cfg := config.Server{AuditFile: path, AuditFileMode: config.DefaultAuditFileMode, AuditURL: receiver.URL + "/audit"}

	auditor, err := openAudit(cfg, zap.NewNop())
	require.NoError(t, err)

	srv := newServer(cfg, repository.NewMemStorage(), nil, zap.NewNop(), auditor)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/update/gauge/Alloc/12.5", nil))
	require.Equal(t, http.StatusOK, rec.Code)

	closeAudit(auditor, zap.NewNop())

	line, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(line), `"metrics":["Alloc"],"ip_address":"192.0.2.1"`)

	require.Len(t, bodies, 1)
	assert.JSONEq(t, string(line), <-bodies)
}

func TestRunRejectsAuditToMetricsFile(t *testing.T) {
	const saved = `[{"id":"Alloc","type":"gauge","value":1}]`

	dir := t.TempDir()
	metrics := filepath.Join(dir, "metrics.json")
	link := filepath.Join(dir, "link.json")
	require.NoError(t, os.WriteFile(metrics, []byte(saved), 0o644))
	require.NoError(t, os.Symlink(metrics, link))

	tmpLink := filepath.Join(dir, "tmp-link.json")
	require.NoError(t, os.Symlink(metrics+".tmp", tmpLink))

	missing := filepath.Join(dir, "missing.json")

	tests := []struct {
		name  string
		file  string
		audit string
	}{
		{"тот же путь", metrics, metrics},
		{"другая запись пути", metrics, dir + "/./metrics.json"},
		{"ссылка", metrics, link},
		{"файла ещё нет", missing, missing},
		{"временный файл метрик", metrics, metrics + ".tmp"},
		{"временный файл, метрик ещё нет", missing, missing + ".tmp"},
		{"ссылка на временный файл", metrics, tmpLink},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()

			cfg := config.Server{
				Address:         "127.0.0.1:0",
				StoreInterval:   time.Hour,
				FileStoragePath: tt.file,
				AuditFile:       tt.audit,
				AuditFileMode:   config.DefaultAuditFileMode,
			}

			assert.ErrorContains(t, run(ctx, cfg, zap.NewNop()), "conflicts with metrics storage file")
		})
	}

	data, err := os.ReadFile(metrics)
	require.NoError(t, err)
	assert.Equal(t, saved, string(data))
}

func TestCheckAuditFileAllowsOtherFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "metrics.json")
	require.NoError(t, os.WriteFile(path, nil, 0o644))

	postgres := config.Server{DatabaseDSN: "postgres://127.0.0.1:1/metrics", FileStoragePath: path, AuditFile: path}
	assert.NoError(t, checkAuditFile(postgres, openAuditFile(t, path)), "в режиме PostgreSQL файл метрик не используется")

	other := config.Server{FileStoragePath: filepath.Join(dir, "missing.json"), AuditFile: path}
	assert.NoError(t, checkAuditFile(other, openAuditFile(t, path)))
}

func TestCheckAuditFileUsesOpenedFile(t *testing.T) {
	tests := []struct {
		name     string
		opened   string
		replaced string
		conflict bool
	}{
		{"открыт файл метрик, путь ведёт на другой", "metrics.json", "other.log", true},
		{"открыт другой файл, путь ведёт на метрики", "other.log", "metrics.json", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			metrics := filepath.Join(dir, "metrics.json")
			link := filepath.Join(dir, "audit.log")
			require.NoError(t, os.WriteFile(metrics, []byte("[]"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "other.log"), nil, 0o644))

			require.NoError(t, os.Symlink(filepath.Join(dir, tt.opened), link))
			observer := openAuditFile(t, link)

			require.NoError(t, os.Remove(link))
			require.NoError(t, os.Symlink(filepath.Join(dir, tt.replaced), link))

			err := checkAuditFile(config.Server{FileStoragePath: metrics, AuditFile: link}, observer)
			if tt.conflict {
				assert.ErrorContains(t, err, "conflicts with metrics storage file")
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestOpenAuditWarnsAboutWideFileMode(t *testing.T) {
	tests := []struct {
		name     string
		existing os.FileMode
		mode     os.FileMode
		wantWarn bool
	}{
		{"новый файл", 0, 0o600, false},
		{"права совпадают", 0o600, 0o600, false},
		{"права строже заданных", 0o600, 0o640, false},
		{"права шире заданных", 0o644, 0o600, true},
		{"широкие права заданы явно", 0o644, 0o644, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "audit.log")
			if tt.existing != 0 {
				require.NoError(t, os.WriteFile(path, nil, tt.existing))
				require.NoError(t, os.Chmod(path, tt.existing))
			}

			core, logs := observer.New(zapcore.WarnLevel)
			auditor, err := openAudit(config.Server{AuditFile: path, AuditFileMode: tt.mode}, zap.New(core))
			require.NoError(t, err)
			closeAudit(auditor, zap.NewNop())

			if !tt.wantWarn {
				assert.Empty(t, logs.All())
				return
			}

			require.Equal(t, 1, logs.Len())
			fields := logs.All()[0].ContextMap()
			assert.Equal(t, "0644", fields["mode"])
			assert.Equal(t, "0600", fields["configured_mode"])
		})
	}
}

func openAuditFile(t *testing.T, path string) *audit.FileObserver {
	t.Helper()

	observer, err := audit.NewFileObserver(path, config.DefaultAuditFileMode)
	require.NoError(t, err)
	t.Cleanup(func() { observer.Close() })

	return observer
}
