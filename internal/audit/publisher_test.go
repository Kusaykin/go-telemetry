package audit

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

type fakeObserver struct {
	notify func(ctx context.Context, e Event) error

	mu     sync.Mutex
	events []Event
	closed bool
}

func (f *fakeObserver) Notify(ctx context.Context, e Event) error {
	if f.notify != nil {
		if err := f.notify(ctx, e); err != nil {
			return err
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, e)

	return nil
}

func (f *fakeObserver) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true

	return nil
}

func (f *fakeObserver) received() []Event {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]Event(nil), f.events...)
}

func event(ts int64) Event {
	return Event{TS: ts, Metrics: []string{"Alloc"}, IPAddress: "192.168.0.42"}
}

func TestPublisherDeliversToAll(t *testing.T) {
	first, second := &fakeObserver{}, &fakeObserver{}
	p := NewPublisher(zap.NewNop())
	p.Subscribe("first", first)
	p.Subscribe("second", second)

	want := []Event{event(1), event(2), event(3)}
	for _, e := range want {
		p.Publish(e)
	}

	require.NoError(t, p.Close(context.Background()))
	for _, o := range []*fakeObserver{first, second} {
		assert.Equal(t, want, o.received(), "Close дожидается доставки, порядок сохраняется")
		assert.True(t, o.closed)
	}
}

func TestPublisherWithoutObservers(t *testing.T) {
	p := NewPublisher(zap.NewNop())

	p.Publish(event(1))

	assert.NoError(t, p.Close(context.Background()))
}

func TestPublisherPublishAfterClose(t *testing.T) {
	core, logs := observer.New(zapcore.WarnLevel)
	o := &fakeObserver{}
	p := NewPublisher(zap.New(core))
	p.Subscribe("test", o)
	p.Publish(event(1))
	require.NoError(t, p.Close(context.Background()))

	require.NotPanics(t, func() { p.Publish(event(2)) })

	assert.Equal(t, []Event{event(1)}, o.received())
	assert.Equal(t, 1, logs.FilterMessage("audit: publisher is closed, event dropped").Len())
}

func TestPublisherPublishDuringClose(t *testing.T) {
	const (
		goroutines = 8
		events     = 50
	)

	core, logs := observer.New(zapcore.WarnLevel)
	o := &fakeObserver{}
	p := NewPublisher(zap.New(core))
	p.Subscribe("test", o)

	var wg sync.WaitGroup
	started := make(chan struct{}, goroutines)
	for range goroutines {
		wg.Go(func() {
			started <- struct{}{}
			assert.NotPanics(t, func() {
				for range events {
					p.Publish(event(1))
				}
			})
		})
	}
	<-started
	require.NoError(t, p.Close(context.Background()))
	wg.Wait()

	dropped := logs.FilterMessage("audit: publisher is closed, event dropped").Len()
	assert.Equal(t, goroutines*events, len(o.received())+dropped, "событие либо доставлено, либо отмечено в логе")
}

func TestPublisherRepeatedClose(t *testing.T) {
	errClose := errors.New("close failed")
	o := &closeCounter{err: errClose}
	p := NewPublisher(zap.NewNop())
	p.Subscribe("test", o)

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { assert.ErrorIs(t, p.Close(context.Background()), errClose) })
	}
	wg.Wait()

	assert.EqualValues(t, 1, o.closed.Load(), "приёмник закрывается один раз")
}

type closeCounter struct {
	fakeObserver
	err    error
	closed atomic.Int64
}

func (c *closeCounter) Close() error {
	c.closed.Add(1)

	return c.err
}

func TestPublisherLogsFailedDelivery(t *testing.T) {
	core, logs := observer.New(zapcore.ErrorLevel)
	broken := &fakeObserver{notify: func(context.Context, Event) error { return errors.New("disk is full") }}
	healthy := &fakeObserver{}

	p := NewPublisher(zap.New(core))
	p.Subscribe("broken", broken)
	p.Subscribe("healthy", healthy)
	p.Publish(event(1))
	p.Publish(event(2))

	require.NoError(t, p.Close(context.Background()))
	assert.Len(t, healthy.received(), 2)

	entries := logs.FilterMessage("audit: event not delivered").All()
	require.Len(t, entries, 2)
	assert.Equal(t, "broken", entries[0].ContextMap()["observer"])
	assert.Equal(t, "disk is full", entries[0].ContextMap()["error"])
}

func TestPublisherStuckObserver(t *testing.T) {
	const events = 5

	core, logs := observer.New(zapcore.WarnLevel)
	started := make(chan struct{}, events)
	stuck := &fakeObserver{notify: func(ctx context.Context, _ Event) error {
		started <- struct{}{}
		<-ctx.Done()

		return ctx.Err()
	}}
	healthy := &fakeObserver{}

	p := NewPublisher(zap.New(core))
	p.maxEvents = 2
	p.Subscribe("stuck", stuck)
	p.maxEvents = events
	p.Subscribe("healthy", healthy)

	p.Publish(event(0))
	<-started // первое событие забрано из очереди, в ней свободны оба места
	for i := 1; i < events; i++ {
		p.Publish(event(int64(i)))
	}

	assert.Eventually(t, func() bool { return len(healthy.received()) == events }, 5*time.Second, time.Millisecond,
		"зависший приёмник не должен задерживать остальных")
	assert.Equal(t, 2, logs.FilterMessage("audit: queue is full, event dropped").Len())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	assert.EqualError(t, p.Close(ctx), "audit stuck: 3 events not delivered")
	assert.True(t, stuck.closed)
	assert.True(t, healthy.closed)
}

func TestPublisherCloseDoesNotWaitForBlockedObserver(t *testing.T) {
	release := make(chan struct{})
	blocked := &fakeObserver{notify: func(context.Context, Event) error {
		<-release // не реагирует на отмену, как запись в зависший файл
		return nil
	}}
	healthy := &fakeObserver{}

	p := NewPublisher(zap.NewNop())
	p.Subscribe("blocked", blocked)
	p.Subscribe("healthy", healthy)
	p.Publish(event(1))
	p.Publish(event(2))

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	closed := make(chan error, 1)
	go func() { closed <- p.Close(ctx) }()

	select {
	case err := <-closed:
		assert.EqualError(t, err, "audit blocked: observer is stuck, 2 events not delivered")
	case <-time.After(cancelGrace + 5*time.Second):
		t.Error("Close завис вместе с приёмником")
	}

	assert.Len(t, healthy.received(), 2)
	assert.True(t, healthy.closed)

	close(release)
}

func TestPublisherCloseWithoutDeadline(t *testing.T) {
	release := make(chan struct{})
	defer close(release)

	tests := []struct {
		name    string
		notify  func(ctx context.Context, e Event) error
		wantErr string
	}{
		{
			"приёмник не реагирует на отмену",
			func(context.Context, Event) error { <-release; return nil },
			"audit test: observer is stuck, 2 events not delivered",
		},
		{
			"приёмник ждёт отмены",
			func(ctx context.Context, _ Event) error { <-ctx.Done(); return ctx.Err() },
			"audit test: 2 events not delivered",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewPublisher(zap.NewNop())
			p.closeTimeout = 50 * time.Millisecond
			p.Subscribe("test", &fakeObserver{notify: tt.notify})
			p.Publish(event(1))
			p.Publish(event(2))

			closed := make(chan error, 1)
			go func() { closed <- p.Close(context.Background()) }()

			select {
			case err := <-closed:
				assert.EqualError(t, err, tt.wantErr)
			case <-time.After(5 * time.Second):
				t.Fatal("Close без дедлайна не вернулся")
			}
		})
	}
}

func TestPublisherCloseKeepsLongerDeadline(t *testing.T) {
	o := &fakeObserver{notify: func(ctx context.Context, _ Event) error {
		select {
		case <-time.After(200 * time.Millisecond):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	p := NewPublisher(zap.NewNop())
	p.closeTimeout = 10 * time.Millisecond
	p.Subscribe("test", o)
	p.Publish(event(1))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	require.NoError(t, p.Close(ctx))
	assert.Len(t, o.received(), 1)
}

func TestPublisherLimitsQueueBytes(t *testing.T) {
	core, logs := observer.New(zapcore.WarnLevel)
	started, release := make(chan struct{}, 4), make(chan struct{})
	slow := &fakeObserver{notify: func(context.Context, Event) error {
		started <- struct{}{}
		<-release
		return nil
	}}

	p := NewPublisher(zap.New(core))
	p.maxBytes = 2 * event(0).size()
	p.Subscribe("slow", slow)

	p.Publish(event(1))
	<-started
	p.Publish(event(2))
	p.Publish(event(3)) // событие 1 ещё доставляется и занимает память
	assert.Equal(t, 1, logs.FilterMessage("audit: queue is full, event dropped").Len())

	release <- struct{}{}
	<-started // событие 1 доставлено, место освободилось
	p.Publish(event(4))

	close(release)
	require.NoError(t, p.Close(context.Background()))
	assert.Equal(t, []Event{event(1), event(2), event(4)}, slow.received())
}

func lostEvents(logs *observer.ObservedLogs, name string) int64 {
	var total int64
	for _, entry := range logs.FilterMessage("audit: events lost").All() {
		if fields := entry.ContextMap(); fields["observer"] == name {
			total += fields["count"].(int64)
		}
	}

	return total
}

func TestPublisherReportsAllLossesWithSampling(t *testing.T) {
	const events = 1000

	core, logs := observer.New(zapcore.WarnLevel)
	// Те же параметры, что у zap.NewProductionConfig, но с окном на весь тест.
	sampled := zapcore.NewSamplerWithOptions(core, time.Hour, 100, 100)
	broken := &fakeObserver{notify: func(context.Context, Event) error { return errors.New("disk is full") }}
	healthy := &fakeObserver{}

	p := NewPublisher(zap.New(sampled))
	p.Subscribe("broken", broken)
	p.Subscribe("healthy", healthy)
	for i := range events {
		p.Publish(event(int64(i)))
	}

	require.NoError(t, p.Close(context.Background()))
	require.Less(t, logs.FilterMessage("audit: event not delivered").Len(), events, "логгер должен прореживать записи")
	assert.EqualValues(t, events, lostEvents(logs, "broken"))
	assert.Zero(t, lostEvents(logs, "healthy"))
}

func TestPublisherReportsLossesBeforeClose(t *testing.T) {
	core, logs := observer.New(zapcore.WarnLevel)
	started, release := make(chan struct{}, 2), make(chan struct{})
	slow := &fakeObserver{notify: func(context.Context, Event) error {
		started <- struct{}{}
		<-release
		return nil
	}}

	p := NewPublisher(zap.New(core))
	p.maxEvents = 1
	p.reportEvery = time.Millisecond
	p.Subscribe("slow", slow)

	p.Publish(event(1))
	<-started // событие 1 доставляется, очередь пуста
	for i := 2; i <= 5; i++ {
		p.Publish(event(int64(i)))
	}

	assert.Eventually(t, func() bool { return lostEvents(logs, "slow") == 3 }, 5*time.Second, time.Millisecond,
		"потери видны в логе, даже пока приёмник занят")

	close(release)
	require.NoError(t, p.Close(context.Background()))
	assert.EqualValues(t, 3, lostEvents(logs, "slow"), "Close не учитывает те же потери повторно")
}
