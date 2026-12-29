// Package logger создаёт логгеры zap для сервера и агента.
package logger

import (
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// NewJSON создаёт логгер с записями в JSON. Уровень level — debug, info, warn, error и
// другие уровни zap. Частые одинаковые записи прореживаются.
func NewJSON(level string) (*zap.Logger, error) {
	return build(zap.NewProductionConfig(), level)
}

// NewConsole создаёт логгер с цветным выводом для чтения в терминале.
func NewConsole(level string) (*zap.Logger, error) {
	cfg := zap.NewDevelopmentConfig()
	cfg.Development = false
	cfg.EncoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
	cfg.DisableCaller = true

	return build(cfg, level)
}

func build(cfg zap.Config, level string) (*zap.Logger, error) {
	lvl, err := zap.ParseAtomicLevel(level)
	if err != nil {
		return nil, err
	}

	cfg.Level = lvl
	cfg.DisableStacktrace = true

	return cfg.Build()
}
