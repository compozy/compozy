package github

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	credentialLookupTimeout = 5 * time.Second
	credentialSourceBinding = "binding"
)

type credential struct {
	token  string
	source string
}

type credentialResolver struct {
	getenv   func(string) string
	lookPath func(string) (string, error)
	runGH    func(context.Context, string) ([]byte, error)
}

func newCredentialResolver() credentialResolver {
	return credentialResolver{
		getenv:   os.Getenv,
		lookPath: exec.LookPath,
		runGH: func(ctx context.Context, path string) ([]byte, error) {
			return exec.CommandContext(ctx, path, "auth", "token").Output()
		},
	}
}

// credentialFlight is one running native lookup. Its fields are final when done closes.
type credentialFlight struct {
	done  chan struct{}
	value credential
	err   error
}

// sharedCredential runs one native lookup for all requests that arrive while it runs. Requests for many branches
// then start one gh process and reach the pull request batch together. Nothing is kept after the lookup ends, so
// the next request sees a changed login.
func (p *Provider) sharedCredential(ctx context.Context) (credential, error) {
	if bound := p.credentials.bound(); bound.token != "" {
		return bound, nil
	}
	p.batchMu.Lock()
	if !p.openBatchesLocked() {
		p.batchMu.Unlock()
		return credential{}, context.Canceled
	}
	flight := p.credentialFlight
	if flight == nil {
		flight = &credentialFlight{done: make(chan struct{})}
		p.credentialFlight = flight
		p.batchWG.Go(func() { p.runCredentialFlight(ctx, flight) })
	}
	p.batchMu.Unlock()
	select {
	case <-ctx.Done():
		return credential{}, ctx.Err()
	case <-flight.done:
		return flight.value, flight.err
	}
}

func (p *Provider) runCredentialFlight(ctx context.Context, flight *credentialFlight) {
	// Each caller keeps its cancellation; one disconnect must not cancel its siblings' lookup.
	lookupCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	stop := context.AfterFunc(p.batchCtx, cancel)
	defer stop()
	flight.value, flight.err = p.credentials.resolve(lookupCtx)
	p.batchMu.Lock()
	p.credentialFlight = nil
	p.batchMu.Unlock()
	close(flight.done)
}

func (r credentialResolver) bound() credential {
	if token := strings.TrimSpace(r.getenv("GITHUB_TOKEN")); token != "" {
		return credential{token: token, source: credentialSourceBinding}
	}
	return credential{}
}

func (r credentialResolver) resolve(ctx context.Context) (credential, error) {
	if bound := r.bound(); bound.token != "" {
		return bound, nil
	}
	path, err := r.lookPath("gh")
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return credential{}, nil
		}
		return credential{}, err
	}
	lookupCtx, cancel := context.WithTimeout(ctx, credentialLookupTimeout)
	defer cancel()
	token, err := r.runGH(lookupCtx, path)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return credential{}, ctxErr
		}
		if lookupErr := lookupCtx.Err(); lookupErr != nil {
			return credential{}, lookupErr
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return credential{}, err
		}
		return credential{}, nil
	}
	value := strings.TrimSpace(string(token))
	if value == "" {
		return credential{}, nil
	}
	return credential{token: value, source: "gh"}, nil
}
