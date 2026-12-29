package config

import (
	"io"
	"time"
)

// Значения по умолчанию и ограничения настроек агента.
const (
	DefaultPollInterval   = 2 * time.Second
	DefaultReportInterval = 10 * time.Second
	DefaultRateLimit      = 1
	MaxRateLimit          = 1024
)

// Agent — настройки агента.
type Agent struct {
	// Address — адрес сервера в формате host:port.
	Address string
	// PollInterval — как часто собирать метрики.
	PollInterval time.Duration
	// ReportInterval — как часто отправлять отчёт.
	ReportInterval time.Duration
	// Key — ключ подписи; пусто — без подписи.
	Key string
	// RateLimit — максимум одновременных запросов к серверу.
	RateLimit int
}

// DefaultAgent возвращает настройки агента по умолчанию.
func DefaultAgent() Agent {
	return Agent{
		Address:        DefaultAddress,
		PollInterval:   DefaultPollInterval,
		ReportInterval: DefaultReportInterval,
		RateLimit:      DefaultRateLimit,
	}
}

// LoadAgent читает настройки агента из аргументов args и переменных окружения. Если
// lookup равен nil, переменные не читаются. Ошибки и справка выводятся в errOut.
func LoadAgent(args []string, lookup LookupEnv, errOut io.Writer) (Agent, error) {
	cfg := DefaultAgent()

	fs := newFlagSet("agent", errOut)
	fs.stringVar(&cfg.Address, "a", envAddress, addressUsage)
	fs.secondsVar(&cfg.ReportInterval, "r", envReportInterval, "частота отправки метрик на сервер, `секунды`")
	fs.secondsVar(&cfg.PollInterval, "p", envPollInterval, "частота опроса метрик из runtime, `секунды`")
	fs.stringVar(&cfg.Key, "k", envKey, keyUsage)
	fs.boundedIntVar(&cfg.RateLimit, "l", envRateLimit, "максимальное `число` одновременных запросов к серверу", MaxRateLimit)

	if err := fs.parse(args, lookup); err != nil {
		return Agent{}, err
	}

	return cfg, nil
}
