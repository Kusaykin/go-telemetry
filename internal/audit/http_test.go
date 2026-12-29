package audit

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const auditURL = "http://audit.example/log?id=hidden-part"

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newTestObserver(f roundTripFunc) *HTTPObserver {
	o := NewHTTPObserver(auditURL)
	o.client.Transport = f

	return o
}

func response(r *http.Request, status int) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Location": {"http://audit.example/other"}},
		Body:       io.NopCloser(strings.NewReader("")),
		Request:    r,
	}
}

func TestHTTPObserverIgnoresDefaultTransport(t *testing.T) {
	var received atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { received.Add(1) }))
	defer srv.Close()

	original := http.DefaultTransport
	defer func() { http.DefaultTransport = original }()
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("запрос ушёл через http.DefaultTransport")
	})

	o := NewHTTPObserver(srv.URL)
	defer o.Close()

	require.NoError(t, o.Notify(context.Background(), event(1)))
	assert.EqualValues(t, 1, received.Load())

	transport, ok := o.client.Transport.(*http.Transport)
	require.True(t, ok)
	assert.NotNil(t, transport.Proxy, "прокси из переменных окружения должен работать")
	assert.Equal(t, idleConnTimeout, transport.IdleConnTimeout)
}

func TestHTTPObserverSendsEvent(t *testing.T) {
	calls := 0
	o := newTestObserver(func(r *http.Request) (*http.Response, error) {
		calls++
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, auditURL, r.URL.String())
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))

		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.JSONEq(t, `{"ts":1,"metrics":["Alloc"],"ip_address":"192.168.0.42"}`, string(body))

		return response(r, http.StatusOK), nil
	})

	require.NoError(t, o.Notify(context.Background(), event(1)))
	assert.Equal(t, 1, calls)
	assert.NoError(t, o.Close())
}

func TestHTTPObserverStatus(t *testing.T) {
	tests := []struct {
		status  int
		wantErr bool
	}{
		{http.StatusCreated, false},
		{http.StatusNoContent, false},
		{http.StatusFound, true},
		{http.StatusBadRequest, true},
		{http.StatusInternalServerError, true},
	}

	for _, tt := range tests {
		t.Run(http.StatusText(tt.status), func(t *testing.T) {
			calls := 0
			o := newTestObserver(func(r *http.Request) (*http.Response, error) {
				calls++
				return response(r, tt.status), nil
			})

			err := o.Notify(context.Background(), event(1))

			assert.Equal(t, tt.wantErr, err != nil)
			assert.Equal(t, 1, calls, "без повторов и переходов по редиректу")
		})
	}
}

func TestHTTPObserverHidesURLInError(t *testing.T) {
	errDial := errors.New("connection refused")
	o := newTestObserver(func(*http.Request) (*http.Response, error) { return nil, errDial })

	err := o.Notify(context.Background(), event(1))

	require.ErrorIs(t, err, errDial)
	assert.NotContains(t, err.Error(), "hidden-part")
}

func TestHTTPObserverTimeout(t *testing.T) {
	o := newTestObserver(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	assert.Equal(t, requestTimeout, o.client.Timeout)
	o.client.Timeout = 10 * time.Millisecond

	assert.Error(t, o.Notify(context.Background(), event(1)))
}

func TestHTTPObserverResendsOnClosedConnection(t *testing.T) {
	keys := make(chan string, 3)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys <- r.Header.Get("Idempotency-Key")

		if calls.Add(1) != 2 {
			return
		}

		// Второй запрос пришёл по уже использованному соединению, рвём его без ответа.
		conn, _, err := w.(http.Hijacker).Hijack()
		if assert.NoError(t, err) {
			conn.Close()
		}
	}))
	defer srv.Close()

	o := NewHTTPObserver(srv.URL)
	require.NoError(t, o.Notify(context.Background(), event(1)))
	require.NoError(t, o.Notify(context.Background(), event(2)))
	require.NoError(t, o.Close())

	require.Len(t, keys, 3)
	first, second, repeated := <-keys, <-keys, <-keys
	assert.NotEmpty(t, first)
	assert.NotEqual(t, first, second, "у каждого события свой ключ")
	assert.Equal(t, second, repeated, "повтор отправляется с тем же ключом")
}
