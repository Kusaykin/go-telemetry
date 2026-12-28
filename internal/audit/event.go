package audit

const nameOverhead = 32

type Event struct {
	TS        int64    `json:"ts"`
	Metrics   []string `json:"metrics"`
	IPAddress string   `json:"ip_address"`
}

func (e Event) size() int64 {
	size := nameOverhead + len(e.IPAddress)
	for _, name := range e.Metrics {
		size += nameOverhead + len(name)
	}

	return int64(size)
}
