package session

import (
	"context"
	"sync"
)

// sessionStartLifecycle owns all mutable state for sessions still starting.
type sessionStartLifecycle struct {
	mu          sync.Mutex
	runs        map[string]*sessionStartRun
	stopWaiters map[*startStopWaiter]struct{}
	wg          sync.WaitGroup
	closing     bool
}

// sessionResumeLifecycle owns coalesced stopped-session resume runs.
type sessionResumeLifecycle struct {
	mu            sync.Mutex
	runs          map[string]*sessionResumeRun
	retryCtx      context.Context
	cancelRetries context.CancelFunc
	closing       bool
}

// sessionProcessWatchLifecycle owns the shared context and admitted process watchers.
type sessionProcessWatchLifecycle struct {
	mu      sync.Mutex
	runs    map[*processWatchRun]struct{}
	ctx     context.Context
	cancel  context.CancelFunc
	closing bool
}
