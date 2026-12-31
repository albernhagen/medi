package history

import (
	"context"
	"sync"
)

// task is one Firestore read.
type task func(ctx context.Context) error

// reader runs one request's Firestore reads, at most maxReads at a time. The first one that fails cancels the
// others.
type reader struct {
	ctx   context.Context
	stop  context.CancelCauseFunc
	slots chan struct{}
}

func newReader(ctx context.Context) *reader {
	ctx, stop := context.WithCancelCause(ctx)
	return &reader{ctx: ctx, stop: stop, slots: make(chan struct{}, maxReads)}
}

// all runs the tasks and returns when each has ended.
func (r *reader) all(tasks []task) {
	var group sync.WaitGroup
	for _, t := range tasks {
		group.Go(func() {
			r.slots <- struct{}{}
			defer func() { <-r.slots }()
			if r.ctx.Err() != nil {
				return
			}
			if err := t(r.ctx); err != nil {
				r.stop(err)
			}
		})
	}
	group.Wait()
}

// failed returns why the reads stopped, or nil.
func (r *reader) failed() error { return context.Cause(r.ctx) }
