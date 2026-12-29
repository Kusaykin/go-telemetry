package logger_test

import (
	"testing"

	"github.com/Kusaykin/go-telemetry/internal/logger"
	"github.com/stretchr/testify/assert"
)

func TestTruncate(t *testing.T) {
	tests := []struct {
		name string
		s    string
		want string
	}{
		{name: "короче лимита", s: "abc", want: "abc"},
		{name: "ровно лимит", s: "abcde", want: "abcde"},
		{name: "длиннее лимита", s: "abcdef", want: "abcde…"},
		{name: "символ не разрезается", s: "абв", want: "аб…"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, logger.Truncate(tt.s, 5))
		})
	}
}
