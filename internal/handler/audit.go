package handler

import (
	"net"
	"net/http"
	"time"

	"github.com/Kusaykin/go-telemetry/internal/audit"
	models "github.com/Kusaykin/go-telemetry/internal/model"
)

// Auditor принимает события аудита об успешно сохранённых метриках.
type Auditor interface {
	// Publish принимает событие. Не должен задерживать обработку запроса.
	Publish(e audit.Event)
}

func (h *Handler) audit(r *http.Request, names ...string) {
	if h.auditor == nil || len(names) == 0 {
		return
	}

	h.auditor.Publish(audit.Event{
		TS:        time.Now().Unix(),
		Metrics:   names,
		IPAddress: clientIP(r),
	})
}

func uniqueNames(metrics []models.Metrics) []string {
	var names []string
	seen := make(map[string]struct{}, len(metrics))
	for _, m := range metrics {
		if _, ok := seen[m.ID]; ok {
			continue
		}

		seen[m.ID] = struct{}{}
		names = append(names, m.ID)
	}

	return names
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}

	return host
}
