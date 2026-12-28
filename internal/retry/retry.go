// Package retry повторяет операции после временных ошибок.
package retry

import (
	"context"
	"errors"
	"time"
)

// Delays возвращает паузы между попытками: 1, 3 и 5 секунд.
func Delays() []time.Duration {
	return []time.Duration{time.Second, 3 * time.Second, 5 * time.Second}
}

// Total возвращает сумму пауз.
func Total(delays []time.Duration) time.Duration {
	var total time.Duration
	for _, d := range delays {
		total += d
	}

	return total
}

// Do вызывает fn и, если ошибка подходит под retriable, повторяет вызов после каждой
// паузы из delays. Возвращает результат последней попытки. Если ctx отменён во время
// паузы, возвращает ошибку fn вместе с ошибкой ctx.
func Do(ctx context.Context, delays []time.Duration, retriable func(error) bool, fn func() error) error {
	err := fn()

	for _, delay := range delays {
		if err == nil || !retriable(err) {
			return err
		}

		if werr := wait(ctx, delay); werr != nil {
			return errors.Join(err, werr)
		}

		err = fn()
	}

	return err
}

func wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
