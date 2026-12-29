package agent

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/mailru/easyjson"

	"github.com/Kusaykin/go-telemetry/internal/compress"
	models "github.com/Kusaykin/go-telemetry/internal/model"
	"github.com/Kusaykin/go-telemetry/internal/retry"
	"github.com/Kusaykin/go-telemetry/internal/sign"
)

const (
	requestTimeout  = 15 * time.Second
	dialTimeout     = 2 * time.Second
	idleConnTimeout = 90 * time.Second
	contentTypeJSON = "application/json"
)

// Client отправляет метрики на сервер по HTTP.
type Client struct {
	rest   *resty.Client
	delays []time.Duration
	key    []byte
}

// NewClient создаёт клиента для сервера addr в формате host:port. Если key не
// пустой, запросы подписываются HMAC-SHA256.
func NewClient(addr, key string) *Client {
	transport := &http.Transport{
		Proxy:           http.ProxyFromEnvironment,
		DialContext:     (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}).DialContext,
		IdleConnTimeout: idleConnTimeout,
	}

	return &Client{
		rest: resty.New().
			SetTransport(transport).
			SetBaseURL("http://"+addr).
			SetTimeout(requestTimeout).
			SetHeader("Content-Type", contentTypeJSON),
		delays: retry.Delays(),
		key:    []byte(key),
	}
}

// SendBatch отправляет метрики одним запросом POST /updates/ в JSON, сжатом gzip.
// Если не удалось соединиться с сервером, повторяет запрос с паузами retry.Delays.
// Пустой список не отправляется.
func (c *Client) SendBatch(ctx context.Context, metrics []models.Metrics) error {
	if len(metrics) == 0 {
		return nil
	}

	if err := c.post(ctx, "/updates/", models.MetricsList(metrics)); err != nil {
		return fmt.Errorf("send batch of %d: %w", len(metrics), err)
	}

	return nil
}

func (c *Client) post(ctx context.Context, path string, v easyjson.Marshaler) error {
	body, err := easyjson.Marshal(v)
	if err != nil {
		return fmt.Errorf("post %s: marshal: %w", path, err)
	}

	var hash string
	if len(c.key) > 0 {
		hash = sign.Sum(body, c.key)
	}

	body, err = compress.Compress(body)
	if err != nil {
		return fmt.Errorf("post %s: compress: %w", path, err)
	}

	var resp *resty.Response
	err = retry.Do(ctx, c.delays, isConnError, func() error {
		req := c.rest.R().
			SetContext(ctx).
			SetHeader("Content-Encoding", "gzip").
			SetBody(body)
		if hash != "" {
			req.SetHeader(sign.Header, hash)
		}

		resp, err = req.Post(path)
		return err
	})
	if err != nil {
		return fmt.Errorf("post %s: %w", path, err)
	}

	if resp.StatusCode() != http.StatusOK {
		return fmt.Errorf("post %s: unexpected status %d", path, resp.StatusCode())
	}

	return nil
}

func isConnError(err error) bool {
	var opErr *net.OpError
	return errors.As(err, &opErr) && opErr.Op == "dial"
}
