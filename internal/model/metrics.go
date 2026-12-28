// Package models описывает метрики, их проверку и формат JSON.
package models

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"unicode/utf8"
)

// Типы метрик: counter накапливает сумму, gauge хранит последнее значение.
const (
	Counter = "counter"
	Gauge   = "gauge"
)

// Metrics — метрика в JSON-запросах и ответах сервера.
//
// NOTE: Не усложняем пример, вводя иерархическую вложенность структур.
// Органичиваясь плоской моделью.
// Delta и Value объявлены через указатели,
// что бы отличать значение "0", от не заданного значения
// и соответственно не кодировать в структуру.
//
//go:generate go run github.com/mailru/easyjson/easyjson -output_filename metrics_easyjson.gen.go metrics.go
//easyjson:json
type Metrics struct {
	// ID — имя метрики, до MaxIDLength символов.
	ID string `json:"id"`
	// MType — тип метрики: Gauge или Counter.
	MType string `json:"type"`
	// Delta — значение counter: в запросе — приращение, в ответе — накопленная сумма.
	Delta *int64 `json:"delta,omitempty"`
	// Value — значение gauge.
	Value *float64 `json:"value,omitempty"`
}

// MetricsList — батч метрик для POST /updates/.
//
//easyjson:json
type MetricsList []Metrics

// MaxIDLength — максимальная длина имени метрики в символах, совпадает с varchar(255) в схеме БД.
const MaxIDLength = 255

// Ошибки проверки имени метрики.
var (
	ErrEmptyID   = errors.New("metric id is empty")
	ErrIDTooLong = errors.New("metric id is too long")
)

// ValidateID проверяет имя метрики. Возвращает ErrEmptyID или ErrIDTooLong.
func ValidateID(id string) error {
	if id == "" {
		return ErrEmptyID
	}

	if n := utf8.RuneCountInString(id); n > MaxIDLength {
		return fmt.Errorf("%w: %d characters, max %d", ErrIDTooLong, n, MaxIDLength)
	}

	return nil
}

// Validate проверяет имя, тип и наличие значения. Для gauge не допускает NaN и Inf.
func (m Metrics) Validate() error {
	if err := ValidateID(m.ID); err != nil {
		return err
	}

	switch m.MType {
	case Gauge:
		if m.Value == nil {
			return fmt.Errorf("gauge %s: value is not set", m.ID)
		}
		if math.IsNaN(*m.Value) || math.IsInf(*m.Value, 0) {
			return fmt.Errorf("gauge %s: value %v is not a finite number", m.ID, *m.Value)
		}
	case Counter:
		if m.Delta == nil {
			return fmt.Errorf("counter %s: delta is not set", m.ID)
		}
	default:
		return fmt.Errorf("metric %s: unknown type %q", m.ID, m.MType)
	}

	return nil
}

// ValueString возвращает значение метрики текстом или ошибку, если метрика некорректна.
func (m Metrics) ValueString() (string, error) {
	if err := m.Validate(); err != nil {
		return "", err
	}

	if m.MType == Gauge {
		return FormatGauge(*m.Value), nil
	}

	return FormatCounter(*m.Delta), nil
}

// FormatGauge форматирует значение gauge без экспоненты и лишних нулей.
func FormatGauge(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// FormatCounter форматирует значение counter.
func FormatCounter(delta int64) string {
	return strconv.FormatInt(delta, 10)
}

// ErrCounterOverflow означает, что сумма counter не помещается в int64.
var ErrCounterOverflow = errors.New("counter overflow")

// AddDelta складывает value и delta. При переполнении возвращает ErrCounterOverflow.
func AddDelta(value, delta int64) (int64, error) {
	sum := value + delta
	if (delta > 0 && sum < value) || (delta < 0 && sum > value) {
		return 0, fmt.Errorf("%w: %d + %d", ErrCounterOverflow, value, delta)
	}

	return sum, nil
}

// InvalidMetricError указывает, какая метрика пакета не прошла проверку.
type InvalidMetricError struct {
	// Index — позиция метрики в пакете, начиная с 0.
	Index int
	// Metric — сама метрика.
	Metric Metrics
	// Err — причина ошибки.
	Err error
}

// Error возвращает текст ошибки с позицией метрики.
func (e *InvalidMetricError) Error() string {
	return fmt.Sprintf("metric %d: %v", e.Index, e.Err)
}

// Unwrap возвращает причину ошибки для errors.Is и errors.As.
func (e *InvalidMetricError) Unwrap() error {
	return e.Err
}

// ValidateBatch проверяет все метрики пакета и для первой некорректной возвращает
// *InvalidMetricError.
func ValidateBatch(metrics []Metrics) error {
	for i, m := range metrics {
		if err := m.Validate(); err != nil {
			return &InvalidMetricError{Index: i, Metric: m, Err: err}
		}
	}

	return nil
}

// Collapse проверяет пакет и сворачивает повторы: для gauge берёт последнее значение,
// для counter — сумму. Возвращает gauge и counter по именам.
func Collapse(metrics []Metrics) (map[string]float64, map[string]int64, error) {
	if err := ValidateBatch(metrics); err != nil {
		return nil, nil, err
	}

	gauges := make(map[string]float64, len(metrics))
	counters := make(map[string]int64)

	for _, m := range metrics {
		switch m.MType {
		case Gauge:
			gauges[m.ID] = *m.Value
		case Counter:
			sum, err := AddDelta(counters[m.ID], *m.Delta)
			if err != nil {
				return nil, nil, fmt.Errorf("counter %s: %w", m.ID, err)
			}
			counters[m.ID] = sum
		}
	}

	return gauges, counters, nil
}
