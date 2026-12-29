package daemon

import (
	"context"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type consentKey struct{ session, place string }

type reachQuestion struct {
	done    chan struct{}
	cancel  context.CancelFunc
	consent workspaceaccess.Consent
	err     error
}

type workspaceAccessConsentCache struct {
	mu      sync.Mutex
	answers map[consentKey]workspaceaccess.Consent
	pending map[consentKey]*reachQuestion
}

var (
	_ workspaceaccess.SessionConsentCache = (*workspaceAccessConsentCache)(nil)
	_ sessionLifecycleObserver            = (*workspaceAccessConsentCache)(nil)
)

func newWorkspaceAccessConsentCache() *workspaceAccessConsentCache {
	return &workspaceAccessConsentCache{
		answers: make(map[consentKey]workspaceaccess.Consent),
		pending: make(map[consentKey]*reachQuestion),
	}
}

func (c *workspaceAccessConsentCache) ConsentFor(
	_ context.Context,
	sessionID, place string,
) (workspaceaccess.Consent, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	answer, ok := c.answers[consentKey{strings.TrimSpace(sessionID), place}]
	return answer, ok
}

func (c *workspaceAccessConsentCache) PutConsent(
	_ context.Context,
	sessionID, place string,
	consent workspaceaccess.Consent,
) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" || place == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.answers[consentKey{sessionID, place}] = consent
}

// Only the displayed call can use a one-time answer. Other calls recheck the place.
func (c *workspaceAccessConsentCache) ask(
	ctx context.Context,
	key consentKey,
	show func(context.Context) (workspaceaccess.Consent, bool, error),
) (bool, error) {
	for {
		c.mu.Lock()
		if answer, ok := c.answers[key]; ok {
			c.mu.Unlock()
			return answer == workspaceaccess.ConsentAllow, nil
		}
		if active := c.pending[key]; active != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return false, ctx.Err()
			case <-active.done:
				if active.err != nil || active.consent != "" {
					return active.consent == workspaceaccess.ConsentAllow, active.err
				}
				continue
			}
		}
		questionCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		question := &reachQuestion{done: make(chan struct{}), cancel: cancel}
		c.pending[key] = question
		c.mu.Unlock()

		consent, allowed, err := show(questionCtx)
		c.mu.Lock()
		if questionCtx.Err() != nil {
			allowed, err = false, questionCtx.Err()
		}
		cancel()
		if err == nil && consent != "" && key.place != "" {
			question.consent = consent
			c.answers[key] = consent
		}
		question.err = err
		delete(c.pending, key)
		close(question.done)
		c.mu.Unlock()
		return allowed, err
	}
}

func (*workspaceAccessConsentCache) OnSessionCreated(context.Context, *session.Session) {}

func (c *workspaceAccessConsentCache) OnSessionStopped(_ context.Context, sess *session.Session) {
	if sess == nil {
		return
	}
	id := strings.TrimSpace(sess.ID)
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.answers {
		if k.session == id {
			delete(c.answers, k)
		}
	}
	for k, q := range c.pending {
		if k.session == id {
			q.cancel()
		}
	}
}
