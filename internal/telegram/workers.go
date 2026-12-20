package telegram

import (
	"context"
	"errors"
	"sync"
)

// WorkerPool keeps updates from one Telegram user ordered while processing users concurrently.
type WorkerPool struct {
	handler *Handler
	queues  []chan Update
	once    sync.Once
}

func NewWorkerPool(handler *Handler, workers, queueSize int) (*WorkerPool, error) {
	if handler == nil || workers < 1 || queueSize < 1 {
		return nil, errors.New("handler, worker count, and queue size must be valid")
	}
	pool := &WorkerPool{handler: handler, queues: make([]chan Update, workers)}
	for i := range pool.queues {
		pool.queues[i] = make(chan Update, queueSize)
	}
	return pool, nil
}

func (p *WorkerPool) Start(ctx context.Context) {
	p.once.Do(func() {
		for _, queue := range p.queues {
			go func(updates <-chan Update) {
				for {
					select {
					case <-ctx.Done():
						return
					case update := <-updates:
						p.handler.Handle(ctx, update)
					}
				}
			}(queue)
		}
	})
}

func (p *WorkerPool) Dispatch(ctx context.Context, update Update) error {
	id := int64(update.UpdateID)
	if update.Message != nil {
		id = update.Message.From.ID
	}
	if update.Callback != nil {
		id = update.Callback.From.ID
	}
	index := int(id % int64(len(p.queues)))
	if index < 0 {
		index = -index
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case p.queues[index] <- update:
		return nil
	}
}
