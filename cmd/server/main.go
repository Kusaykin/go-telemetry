// Команда server принимает метрики по HTTP и хранит их в памяти, файле или PostgreSQL.
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/Kusaykin/go-telemetry/internal/audit"
	"github.com/Kusaykin/go-telemetry/internal/config"
	"github.com/Kusaykin/go-telemetry/internal/handler"
	"github.com/Kusaykin/go-telemetry/internal/logger"
	"github.com/Kusaykin/go-telemetry/internal/repository"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
)

const (
	shutdownTimeout   = 5 * time.Second
	auditCloseTimeout = 5 * time.Second
	dbStartTimeout    = 10 * time.Second
)

func main() {
	cfg, err := config.LoadServer(os.Args[1:], os.LookupEnv, os.Stderr)
	if err != nil {
		os.Exit(config.ExitCode(err))
	}

	log, err := logger.NewJSON(cfg.LogLevel)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer log.Sync()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, cfg, log); err != nil {
		log.Fatal("server stopped", zap.Error(err))
	}
}

type storage interface {
	handler.Storage
	Run(ctx context.Context) error
	Close() error
}

func run(ctx context.Context, cfg config.Server, log *zap.Logger) error {
	auditor, err := openAudit(cfg, log)
	if err != nil {
		return err
	}
	defer closeAudit(auditor, log)

	store, db, err := openStorage(ctx, cfg, log)
	if err != nil {
		return err
	}

	logStartup(cfg, log)

	srv := newServer(cfg, store, db, log, auditor)

	var handlers inflight
	srv.Handler = handlers.wrap(srv.Handler)

	reqCtx, cancelRequests := context.WithCancel(context.Background())
	defer cancelRequests()
	srv.BaseContext = func(net.Listener) context.Context { return reqCtx }

	g, gctx := errgroup.WithContext(ctx)

	g.Go(func() error {
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})

	g.Go(func() error {
		return store.Run(gctx)
	})

	if cfg.PprofAddress != "" {
		servePprof(gctx, g, cfg.PprofAddress)
	}

	g.Go(func() error {
		<-gctx.Done()
		log.Info("shutting down server")

		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()

		err := srv.Shutdown(shutdownCtx)
		if errors.Is(err, context.DeadlineExceeded) {
			log.Warn("shutdown timed out, cancelling in-flight requests")
			cancelRequests()
			err = errors.Join(err, srv.Close())
		}

		if err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}

		return nil
	})

	err = g.Wait()

	handlers.wait()

	return errors.Join(err, store.Close())
}

type inflight struct {
	wg sync.WaitGroup
}

func (f *inflight) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.wg.Add(1)
		defer f.wg.Done()

		next.ServeHTTP(w, r)
	})
}

func (f *inflight) wait() {
	f.wg.Wait()
}

type storageKind string

const (
	storageMemory   storageKind = "memory"
	storageFile     storageKind = "file"
	storagePostgres storageKind = "postgres"
)

func selectStorage(cfg config.Server) storageKind {
	switch {
	case cfg.DatabaseDSN != "":
		return storagePostgres
	case cfg.FileStoragePath != "":
		return storageFile
	default:
		return storageMemory
	}
}

func openStorage(ctx context.Context, cfg config.Server, log *zap.Logger) (storage, handler.Pinger, error) {
	if selectStorage(cfg) != storagePostgres {
		store, err := repository.NewFileStorage(cfg.FileStoragePath, cfg.StoreInterval, cfg.Restore, log)
		if err != nil {
			return nil, nil, err
		}

		return store, store, nil
	}

	startCtx, cancel := context.WithTimeout(ctx, dbStartTimeout)
	defer cancel()

	store, err := repository.NewPostgresStorage(startCtx, cfg.DatabaseDSN)
	if err != nil {
		return nil, nil, err
	}

	return store, store, nil
}

func openAudit(cfg config.Server, log *zap.Logger) (*audit.Publisher, error) {
	publisher := audit.NewPublisher(log)

	if cfg.AuditFile != "" {
		file, err := audit.NewFileObserver(cfg.AuditFile, cfg.AuditFileMode)
		if err != nil {
			return nil, err
		}

		if err := checkAuditFile(cfg, file); err != nil {
			return nil, errors.Join(err, file.Close())
		}

		warnAuditFileMode(cfg, file, log)

		publisher.Subscribe("file", file)
	}

	if cfg.AuditURL != "" {
		publisher.Subscribe("url", audit.NewHTTPObserver(cfg.AuditURL))
	}

	return publisher, nil
}

// checkAuditFile проверяет, что аудит не пишется в файл метрик или в его
// временный файл: хранилище перезаписывает оба при каждом сохранении. Сравнивается
// уже открытый файл аудита: путь к нему после открытия могли подменить.
func checkAuditFile(cfg config.Server, observer *audit.FileObserver) error {
	if selectStorage(cfg) != storageFile {
		return nil
	}

	auditFile, err := observer.Stat()
	if err != nil {
		return fmt.Errorf("check audit file: %w", err)
	}

	for _, path := range []string{cfg.FileStoragePath, repository.TempPath(cfg.FileStoragePath)} {
		storageFile, err := os.Stat(path)
		if err != nil {
			continue
		}

		if os.SameFile(storageFile, auditFile) {
			return fmt.Errorf("audit file %s conflicts with metrics storage file %s", cfg.AuditFile, path)
		}
	}

	return nil
}

// warnAuditFileMode предупреждает, если права существующего файла аудита шире
// заданных. Сами права не меняются.
func warnAuditFileMode(cfg config.Server, observer *audit.FileObserver, log *zap.Logger) {
	info, err := observer.Stat()
	if err != nil {
		log.Warn("check audit file permissions", zap.Error(err))
		return
	}

	mode := info.Mode()
	if !mode.IsRegular() || mode.Perm()&^cfg.AuditFileMode == 0 {
		return
	}

	log.Warn("audit file permissions are wider than configured",
		zap.String("audit_file", cfg.AuditFile),
		zap.String("mode", fmt.Sprintf("%04o", uint32(mode.Perm()))),
		zap.String("configured_mode", fmt.Sprintf("%04o", uint32(cfg.AuditFileMode))),
	)
}

func closeAudit(publisher *audit.Publisher, log *zap.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), auditCloseTimeout)
	defer cancel()

	if err := publisher.Close(ctx); err != nil {
		log.Error("close audit", zap.Error(err))
	}
}

func logStartup(cfg config.Server, log *zap.Logger) {
	kind := selectStorage(cfg)
	fields := []zap.Field{
		zap.String("address", cfg.Address),
		zap.String("storage", string(kind)),
		zap.Bool("signing", cfg.Key != ""),
		zap.String("audit_file", cfg.AuditFile),
		zap.Bool("audit_url", cfg.AuditURL != ""),
		zap.String("pprof_address", cfg.PprofAddress),
	}

	fileFields := []zap.Field{
		zap.Duration("store_interval", cfg.StoreInterval),
		zap.String("file_storage_path", cfg.FileStoragePath),
		zap.Bool("restore", cfg.Restore),
	}

	switch kind {
	case storageFile:
		fields = append(fields, fileFields...)
	case storagePostgres:
		if fileSettingsChanged(cfg) {
			log.Warn("file storage settings (-i, -f, -r) are ignored in postgres mode", fileFields...)
		}
	}

	log.Info("starting server", fields...)
}

func fileSettingsChanged(cfg config.Server) bool {
	return cfg.StoreInterval != config.DefaultStoreInterval ||
		cfg.FileStoragePath != config.DefaultFileStoragePath ||
		cfg.Restore != config.DefaultRestore
}

func newServer(cfg config.Server, store handler.Storage, db handler.Pinger, log *zap.Logger, auditor handler.Auditor) *http.Server {
	return &http.Server{
		Addr:    cfg.Address,
		Handler: handler.NewRouter(store, db, log, cfg.Key, auditor),
	}
}
