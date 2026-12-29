// Package audit рассылает события аудита о полученных метриках. Построен на паттерне
// «Наблюдатель»: Publisher раздаёт события всем подписанным Observer.
package audit

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
)

const (
	maxQueueEvents = 1024
	maxQueueBytes  = 16 << 20
	closeTimeout   = 5 * time.Second
	cancelGrace    = time.Second
	reportInterval = 10 * time.Second
)

// Observer — приёмник событий аудита.
type Observer interface {
	// Notify доставляет событие. Для одного приёмника вызовы идут по очереди.
	Notify(ctx context.Context, e Event) error
	// Close освобождает ресурсы. После него Notify не вызывается.
	Close() error
}

// Publisher раздаёт события приёмникам. У каждого приёмника своя очередь и своя
// горутина, поэтому медленный приёмник не задерживает остальных.
//
// Все Subscribe вызываются до первого Publish. Publish и Close можно вызывать из
// нескольких горутин и в любом порядке.
type Publisher struct {
	log          *zap.Logger
	maxEvents    int
	maxBytes     int64
	reportEvery  time.Duration
	closeTimeout time.Duration
	subs         []*subscription
	reporters    sync.WaitGroup

	mu        sync.RWMutex // не даёт Publish писать в закрытую очередь
	closed    bool
	closeOnce sync.Once
	closeErr  error

	ctx    context.Context
	cancel context.CancelFunc
}

type subscription struct {
	name     string
	observer Observer
	queue    chan Event
	bytes    atomic.Int64
	pending  atomic.Int64
	lost     atomic.Int64 // не доставлены из-за остановки, их число возвращает Close
	dropped  atomic.Int64 // потеряны во время работы и ещё не учтены в логе
	done     chan struct{}
}

// NewPublisher создаёт издателя без приёмников. Ошибки доставки и число потерянных
// событий пишутся в log.
func NewPublisher(log *zap.Logger) *Publisher {
	ctx, cancel := context.WithCancel(context.Background())

	return &Publisher{
		log:          log,
		maxEvents:    maxQueueEvents,
		maxBytes:     maxQueueBytes,
		reportEvery:  reportInterval,
		closeTimeout: closeTimeout,
		ctx:          ctx,
		cancel:       cancel,
	}
}

// Subscribe подключает приёмник o. Имя name используется в логах и ошибках.
// Приёмник закрывает Close издателя.
func (p *Publisher) Subscribe(name string, o Observer) {
	s := &subscription{
		name:     name,
		observer: o,
		queue:    make(chan Event, p.maxEvents),
		done:     make(chan struct{}),
	}
	p.subs = append(p.subs, s)

	go p.deliver(s)

	p.reporters.Add(1)
	go p.report(s)
}

// Publish ставит событие в очередь каждого приёмника и не ждёт доставки. Если
// очередь заполнена или издатель закрыт, событие теряется с записью в лог.
func (p *Publisher) Publish(e Event) {
	size := e.size()

	p.mu.RLock()
	defer p.mu.RUnlock()

	for _, s := range p.subs {
		if p.closed {
			p.log.Warn("audit: publisher is closed, event dropped", zap.String("observer", s.name))
			continue
		}

		if !s.enqueue(e, size, p.maxBytes) {
			s.dropped.Add(1)
			p.log.Warn("audit: queue is full, event dropped", zap.String("observer", s.name))
		}
	}
}

// Close дожидается доставки событий из очередей и закрывает приёмники. После отмены
// ctx недоставленные события отбрасываются, а их число возвращается в ошибке. Если у
// ctx нет дедлайна, доставка ограничена 5 секундами.
//
// Приёмник, который не реагирует на отмену, остаётся незакрытым. Повторный вызов
// дожидается первого и возвращает его результат.
func (p *Publisher) Close(ctx context.Context) error {
	p.closeOnce.Do(func() { p.closeErr = p.close(ctx) })

	return p.closeErr
}

func (p *Publisher) close(ctx context.Context) error {
	p.closeQueues()

	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.closeTimeout)
		defer cancel()
	}

	p.wait(ctx)
	p.cancel()

	graceCtx, cancel := context.WithTimeout(context.Background(), cancelGrace)
	defer cancel()
	p.wait(graceCtx)

	p.reporters.Wait()
	for _, s := range p.subs {
		p.logDropped(s)
	}

	var errs []error
	for _, s := range p.subs {
		if err := s.close(); err != nil {
			errs = append(errs, fmt.Errorf("audit %s: %w", s.name, err))
		}
	}

	return errors.Join(errs...)
}

func (p *Publisher) closeQueues() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.closed = true
	for _, s := range p.subs {
		close(s.queue)
	}
}

func (p *Publisher) wait(ctx context.Context) {
	for _, s := range p.subs {
		select {
		case <-s.done:
		case <-ctx.Done():
			return
		}
	}
}

func (p *Publisher) deliver(s *subscription) {
	defer close(s.done)

	for e := range s.queue {
		p.notify(s, e)
		s.release(e.size())
	}
}

// report периодически пишет в лог число потерянных событий. Сообщений об
// отдельных потерях для подсчёта мало: логгер прореживает одинаковые записи.
func (p *Publisher) report(s *subscription) {
	defer p.reporters.Done()

	ticker := time.NewTicker(p.reportEvery)
	defer ticker.Stop()

	for {
		select {
		case <-p.ctx.Done():
			return
		case <-ticker.C:
			p.logDropped(s)
		}
	}
}

func (p *Publisher) logDropped(s *subscription) {
	if n := s.dropped.Swap(0); n > 0 {
		p.log.Error("audit: events lost", zap.String("observer", s.name), zap.Int64("count", n))
	}
}

func (p *Publisher) notify(s *subscription, e Event) {
	if p.ctx.Err() != nil {
		s.lost.Add(1)
		return
	}

	err := s.observer.Notify(p.ctx, e)
	switch {
	case err == nil:
	case p.ctx.Err() != nil:
		s.lost.Add(1)
	default:
		s.dropped.Add(1)
		p.log.Error("audit: event not delivered", zap.String("observer", s.name), zap.Error(err))
	}
}

func (s *subscription) enqueue(e Event, size, maxBytes int64) bool {
	s.pending.Add(1)
	if s.bytes.Add(size) > maxBytes {
		s.release(size)
		return false
	}

	select {
	case s.queue <- e:
		return true
	default:
		s.release(size)
		return false
	}
}

func (s *subscription) release(size int64) {
	s.bytes.Add(-size)
	s.pending.Add(-1)
}

func (s *subscription) close() error {
	select {
	case <-s.done:
	default:
		return fmt.Errorf("observer is stuck, %d events not delivered", s.lost.Load()+s.pending.Load())
	}

	var errs []error
	if n := s.lost.Load(); n > 0 {
		errs = append(errs, fmt.Errorf("%d events not delivered", n))
	}

	if err := s.observer.Close(); err != nil {
		errs = append(errs, fmt.Errorf("close: %w", err))
	}

	return errors.Join(errs...)
}
