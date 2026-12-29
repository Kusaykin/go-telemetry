package config

import (
	"fmt"
	"io"
	"os"
	"time"
)

// Значения по умолчанию для настроек сервера.
const (
	DefaultStoreInterval   = 300 * time.Second
	DefaultFileStoragePath = "metrics-db.json"
	DefaultRestore         = false
	DefaultAuditFileMode   = os.FileMode(0o600)
	DefaultLogLevel        = "info"

	envStoreInterval   = "STORE_INTERVAL"
	envFileStoragePath = "FILE_STORAGE_PATH"
	envRestore         = "RESTORE"
	envDatabaseDSN     = "DATABASE_DSN"
	envAuditFile       = "AUDIT_FILE"
	envAuditFileMode   = "AUDIT_FILE_MODE"
	envAuditURL        = "AUDIT_URL"
	envPprofAddress    = "PPROF_ADDRESS"
	envLogLevel        = "LOG_LEVEL"
)

// Server — настройки сервера.
type Server struct {
	// Address — адрес, на котором сервер принимает запросы.
	Address string
	// StoreInterval — как часто сохранять метрики в файл; 0 — после каждого обновления.
	StoreInterval time.Duration
	// FileStoragePath — путь к файлу с метриками; пусто — не сохранять.
	FileStoragePath string
	// Restore — загружать ли метрики из файла при старте.
	Restore bool
	// DatabaseDSN — строка подключения к PostgreSQL; пусто — хранить в файле или памяти.
	DatabaseDSN string
	// Key — ключ подписи; пусто — без подписи.
	Key string
	// AuditFile — путь к файлу аудита; пусто — не писать.
	AuditFile string
	// AuditFileMode — права, с которыми создаётся файл аудита.
	AuditFileMode os.FileMode
	// AuditURL — URL приёмника аудита; пусто — не отправлять.
	AuditURL string
	// PprofAddress — адрес отдельного сервера с профилями pprof; пусто — выключен.
	PprofAddress string
	// LogLevel — уровень лога: debug, info, warn или error.
	LogLevel string
}

// DefaultServer возвращает настройки сервера по умолчанию.
func DefaultServer() Server {
	return Server{
		Address:         DefaultAddress,
		StoreInterval:   DefaultStoreInterval,
		FileStoragePath: DefaultFileStoragePath,
		Restore:         DefaultRestore,
		AuditFileMode:   DefaultAuditFileMode,
		LogLevel:        DefaultLogLevel,
	}
}

// LoadServer читает настройки сервера из аргументов args и переменных окружения. Если
// lookup равен nil, переменные не читаются. Ошибки и справка выводятся в errOut.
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
	fs.fileModeVar(&cfg.AuditFileMode, "audit-file-mode", envAuditFileMode,
		"восьмеричные `права`, с которыми создаётся файл аудита")
	fs.stringVar(&cfg.AuditURL, "audit-url", envAuditURL,
		"полный `URL`, на который отправляются события аудита (пусто — не отправлять)")
	fs.stringVar(&cfg.PprofAddress, "pprof-address", envPprofAddress,
		"`адрес` отдельного HTTP-сервера с профилями pprof (пусто — выключен)")
	fs.logLevelVar(&cfg.LogLevel, "log-level", envLogLevel,
		"`уровень` лога: debug, info, warn или error")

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
