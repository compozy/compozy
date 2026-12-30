package mobilepush

import (
	"context"
	"sync"
	"time"
)

// Run replays the last 10 minutes, then follows live transitions until ctx ends. It returns after every
// goroutine it started has stopped.
func (e *Emitter) Run(ctx context.Context) error {
	var workers sync.WaitGroup
	workers.Go(func() { e.deliverLoop(ctx) })
	if e.reminders != nil {
		workers.Go(func() { e.followReminders(ctx) })
	}
	if e.source != nil {
		workers.Go(func() { e.followSource(ctx, e.source) })
	}
	if e.credentials != nil {
		workers.Go(func() { e.followSource(ctx, e.credentials) })
	}
	<-ctx.Done()
	workers.Wait()
	e.observers.Wait()
	return ctx.Err()
}

func (e *Emitter) followSource(ctx context.Context, source Source) {
	for ctx.Err() == nil {
		if err := e.follow(ctx, source); err != nil && ctx.Err() == nil {
			e.logger.WarnContext(ctx, "mobilepush: source stopped", "error", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(resubscribe):
		}
	}
}

// follow subscribes before it replays, so no transition falls between the two reads.
func (e *Emitter) follow(ctx context.Context, source Source) error {
	streamCtx, stop := context.WithCancel(ctx)
	stream, err := source.Subscribe(streamCtx)
	if err != nil {
		stop()
		return err
	}
	defer func() {
		stop()
		// The source closes its stream when its goroutine ends.
		for range stream {
		}
	}()
	replay, err := source.Since(ctx, e.now().Add(-ReplayWindow))
	if err != nil {
		return err
	}
	for _, event := range replay {
		e.accept(event)
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case event, ok := <-stream:
			if !ok {
				return errSourceClosed
			}
			e.accept(event)
		}
	}
}
