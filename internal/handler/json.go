package handler

import (
	"bytes"
	"errors"
	"net/http"

	"github.com/mailru/easyjson"

	"github.com/Kusaykin/go-telemetry/internal/bufpool"
	models "github.com/Kusaykin/go-telemetry/internal/model"
)

const (
	maxBodySize      = 4 << 10
	maxBatchBodySize = 1 << 20

	batchCapacity = 64
)

var errNullBody = errors.New("body is null")

func decodeMetric(w http.ResponseWriter, r *http.Request) (models.Metrics, error) {
	var m models.Metrics

	err := decodeBody(w, r, maxBodySize, &m)

	return m, err
}

func decodeMetrics(w http.ResponseWriter, r *http.Request) (models.MetricsList, error) {
	batch := make(models.MetricsList, 0, batchCapacity)

	err := decodeBody(w, r, maxBatchBodySize, &batch)

	return batch, err
}

func decodeBody(w http.ResponseWriter, r *http.Request, limit int64, v easyjson.Unmarshaler) error {
	buf := bufpool.Get()
	defer bufpool.Put(buf)

	if _, err := buf.ReadFrom(http.MaxBytesReader(w, r.Body, limit)); err != nil {
		return err
	}

	body := buf.Bytes()
	if bytes.Equal(bytes.TrimSpace(body), []byte("null")) {
		return errNullBody
	}

	return easyjson.Unmarshal(body, v)
}

func decodeStatus(err error) int {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return http.StatusRequestEntityTooLarge
	}

	return http.StatusBadRequest
}

func invalidMetricStatus(err error) int {
	if errors.Is(err, models.ErrEmptyID) {
		return http.StatusNotFound
	}

	return http.StatusBadRequest
}

func writeJSON(w http.ResponseWriter, m models.Metrics) {
	body, err := easyjson.Marshal(m)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
