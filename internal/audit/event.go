package audit

const nameOverhead = 32

// Event — событие аудита: какие метрики, когда и с какого адреса получил сервер.
type Event struct {
	// TS — время события, unix timestamp в секундах.
	TS int64 `json:"ts"`
	// Metrics — имена полученных метрик.
	Metrics []string `json:"metrics"`
	// IPAddress — IP-адрес, с которого пришёл запрос.
	IPAddress string `json:"ip_address"`
}

func (e Event) size() int64 {
	size := nameOverhead + len(e.IPAddress)
	for _, name := range e.Metrics {
		size += nameOverhead + len(name)
	}

	return int64(size)
}
