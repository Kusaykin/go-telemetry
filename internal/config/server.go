package config

import (
	"fmt"
	"io"
	"time"
)

const (
	DefaultStoreInterval   = 300 * time.Second
	DefaultFileStoragePath = "metrics-db.json"
	DefaultRestore         = false

	envStoreInterval   = "STORE_INTERVAL"
	envFileStoragePath = "FILE_STORAGE_PATH"
	envRestore         = "RESTORE"
	envDatabaseDSN     = "DATABASE_DSN"
	envAuditFile       = "AUDIT_FILE"
	envAuditURL        = "AUDIT_URL"
	envPprofAddress    = "PPROF_ADDRESS"
)

type Server struct {
	Address         string
	StoreInterval   time.Duration
	FileStoragePath string
	Restore         bool
	DatabaseDSN     string
	Key             string
	AuditFile       string
	AuditURL        string
	PprofAddress    string
}

func DefaultServer() Server {
	return Server{
		Address:         DefaultAddress,
		StoreInterval:   DefaultStoreInterval,
		FileStoragePath: DefaultFileStoragePath,
		Restore:         DefaultRestore,
	}
}

func LoadServer(args []string, lookup LookupEnv, errOut io.Writer) (Server, error) {
	cfg := DefaultServer()

	fs := newFlagSet("server", errOut)
	fs.stringVar(&cfg.Address, "a", envAddress, addressUsage)
	fs.nonNegativeSecondsVar(&cfg.StoreInterval, "i", envStoreInterval,
		"интервал сохранения метрик на диск, `секунды` (0 — синхронная запись)")
	fs.stringVar(&cfg.FileStoragePath, "f", envFileStoragePath,
		"`путь` до файла с сохранёнными метриками (пусто — не сохранять)")
	fs.boolVar(&cfg.Restore, "r", envRestore, "загружать сохранённые метрики из файла при старте")
	fs.stringVar(&cfg.DatabaseDSN, "d", envDatabaseDSN,
		"`строка` подключения к PostgreSQL для хранения метрик (пусто — файл или память)")
	fs.stringVar(&cfg.Key, "k", envKey, keyUsage)
	fs.stringVar(&cfg.AuditFile, "audit-file", envAuditFile,
		"`путь` к файлу, в который дописываются события аудита (пусто — не писать)")
	fs.stringVar(&cfg.AuditURL, "audit-url", envAuditURL,
		"полный `URL`, на который отправляются события аудита (пусто — не отправлять)")
	fs.stringVar(&cfg.PprofAddress, "pprof-address", envPprofAddress,
		"`адрес` отдельного HTTP-сервера с профилями pprof (пусто — выключен)")

	if err := fs.parse(args, lookup); err != nil {
		return Server{}, err
	}

	if cfg.AuditURL != "" {
		if err := validateHTTPURL(cfg.AuditURL); err != nil {
			err = fmt.Errorf("некорректное значение -audit-url или %s: %w", envAuditURL, err)
			fmt.Fprintln(fs.Output(), err)

			return Server{}, err
		}
	}

	return cfg, nil
}
