package githubauth

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/procutil"
)

const lookupTimeout = 5 * time.Second

// Resolver keeps GitHub CLI credentials in memory within its owner's lifetime and environment.
type Resolver struct {
	getenv     func(string) string
	run        func(context.Context) ([]byte, error)
	now        func() time.Time
	lookupGate chan struct{}
	token      string
	expires    time.Time
}

func NewResolver(getenv func(string) string) *Resolver {
	if getenv == nil {
		getenv = os.Getenv
	}
	return &Resolver{
		getenv:     getenv,
		now:        time.Now,
		lookupGate: make(chan struct{}, 1),
		run: func(ctx context.Context) ([]byte, error) {
			return PublicHostToken(ctx, "gh")
		},
	}
}

func (r *Resolver) Resolve(ctx context.Context, origin string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if token := strings.TrimSpace(r.getenv("GITHUB_TOKEN")); token != "" {
		return token, nil
	}
	// The CLI login belongs to github.com; a configured mirror does not own that credential.
	if !IsAPIOriginURL(origin, "https://api.github.com") {
		return "", nil
	}
	select {
	case r.lookupGate <- struct{}{}:
		defer func() { <-r.lookupGate }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if r.now().Before(r.expires) {
		return r.token, nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	raw, err := r.run(lookupCtx)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	r.token = ""
	if err == nil {
		r.token = strings.TrimSpace(string(raw))
	}
	r.expires = r.now().Add(time.Minute)
	return r.token, nil
}

// PublicHostToken asks gh for the github.com login, independent of its default host.
func PublicHostToken(ctx context.Context, executable string) ([]byte, error) {
	command := exec.CommandContext(ctx, executable, "auth", "token", "--hostname", "github.com")
	procutil.ConfigureCommandSession(command)
	command.WaitDelay = time.Second
	command.Env = append(command.Environ(), "GH_PROMPT_DISABLED=1")
	return command.Output()
}
