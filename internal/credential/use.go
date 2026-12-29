package credential

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"maps"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

var envName = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]*$")

func envKey(k string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(k)
	}
	return k
}

func NormalizeUse(u Use) (Use, error) {
	if u.SessionID == "" {
		return Use{}, ErrSessionRequired
	}
	if len(u.Bindings) < 1 || len(u.Bindings) > 8 {
		return Use{}, ErrBindingInvalid
	}
	u.Command = strings.TrimSpace(u.Command)
	u.Args = slices.Clone(u.Args)
	u.Env = maps.Clone(u.Env)
	u.Bindings = slices.Clone(u.Bindings)
	names := make(map[string]bool)
	if err := normalizeDestination(&u, names); err != nil {
		return Use{}, err
	}
	if err := normalizeBindings(&u, names); err != nil {
		return Use{}, err
	}
	slices.SortFunc(u.Bindings, func(a, b Binding) int {
		if a.Env == "" {
			if b.Env == "" {
				return 0
			}
			return 1
		}
		if b.Env == "" {
			return -1
		}
		return cmp.Compare(a.Env, b.Env)
	})
	if len(u.Args) == 0 {
		u.Args = nil
	}
	if len(u.Env) == 0 {
		u.Env = nil
	}
	return u, nil
}

func normalizeDestination(u *Use, names map[string]bool) error {
	switch u.Kind {
	case UsePrompt:
		if u.Terminal == "" || u.Input == "" || len(u.Bindings) != 1 || u.Command != "" || u.Visible ||
			len(u.Env)+len(u.Args) > 0 ||
			u.Cwd != "" {
			return ErrBindingInvalid
		}
	case UseCommand:
		if u.Command == "" || !filepath.IsAbs(u.Cwd) || u.Terminal != "" || u.Input != "" {
			return ErrBindingInvalid
		}
		cwd, err := filepath.EvalSymlinks(u.Cwd)
		if err != nil {
			return ErrBindingInvalid
		}
		u.Cwd = cwd
		size := len(u.Command) + len(cwd)
		for _, a := range u.Args {
			size += len(a) + 1
		}
		for k, v := range u.Env {
			if names[envKey(k)] {
				return ErrBindingInvalid
			}
			names[envKey(k)] = true
			size += len(k) + len(v) + 2
		}
		if size > 4096 {
			return ErrCommandTooLong
		}
	default:
		return ErrBindingInvalid
	}
	return nil
}

func normalizeBindings(u *Use, names map[string]bool) error {
	stdin := false
	for i, b := range u.Bindings {
		if b.Field.ItemID == "" || b.Field.VaultID == "" || b.Field.FieldID == "" ||
			b.Prompt != (u.Kind == UsePrompt) {
			return ErrBindingInvalid
		}
		if b.Stdin || b.Prompt {
			if b.Env != "" || b.Stdin && (b.Prompt || u.Visible) || stdin {
				return ErrBindingInvalid
			}
			stdin = b.Stdin
			continue
		}
		k := envKey(b.Env)
		if invalidEnvName(k, names) {
			return ErrBindingInvalid
		}
		names[k] = true
		u.Bindings[i].Env = k
	}
	return nil
}

func invalidEnvName(k string, names map[string]bool) bool {
	return !envName.MatchString(k) || names[k] || k == "PATH" || k == "HOME" || k == "SHELL" || k == "BROWSER" ||
		strings.HasPrefix(k, "LD_") ||
		strings.HasPrefix(k, "DYLD_") ||
		strings.HasPrefix(k, "COMPOZY_")
}

func (u Use) Digest() (string, error) {
	data, err := json.Marshal(u, json.Deterministic(true))
	if err != nil {
		return "", err
	}
	return remoteproto.CredentialDigest(data), nil
}
func (e *Engine) source(ctx context.Context, caller Caller) (string, error) {
	var revision string
	err := e.read(ctx, func(tx Reader, _ time.Time) error {
		s, err := tx.Session(caller.SessionID)
		if err != nil || !s.Active || s.Ended || s.Caller != caller {
			return ErrSessionRequired
		}
		revision, err = tx.SourceID(s.ProfileID)
		return err
	})
	return revision, err
}

// ResolveUse resolves references for both an approval request and terminal execution.
// The command folder must already reflect the selected workspace and worktree.
func (e *Engine) ResolveUse(
	ctx context.Context,
	caller Caller,
	d Destination,
	refs []FieldBinding,
) (Use, []Field, Prompt, error) {
	u := Use{SessionID: caller.SessionID}
	var prompt Prompt
	if (d.Command == nil) == (d.TerminalID == "") || len(refs) < 1 || len(refs) > 8 {
		return Use{}, nil, prompt, ErrBindingInvalid
	}
	if d.Command != nil {
		c := d.Command
		u.Kind, u.Command, u.Args, u.Cwd, u.Env, u.Visible = UseCommand, c.Command, c.Args, c.Cwd, c.Env, c.Visible
	} else {
		if e.opts.Prompt == nil {
			return Use{}, nil, prompt, ErrPromptMissing
		}
		var err error
		prompt, err = e.opts.Prompt(ctx, caller, d.TerminalID)
		if err != nil {
			return Use{}, nil, prompt, err
		}
		u.Kind, u.Terminal, u.Input = UsePrompt, d.TerminalID, prompt.InputRequestID
	}
	revision, err := e.source(ctx, caller)
	if err != nil {
		return Use{}, nil, prompt, err
	}
	u.SourceID = revision
	if e.opts.Acquire == nil {
		return Use{}, nil, prompt, ErrSourceMissing
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	source, release, err := e.opts.Acquire(ctx, caller.ProfileID, revision)
	if err != nil {
		return Use{}, nil, prompt, err
	}
	defer release()
	byID := make(map[FieldID]Field)
	for _, ref := range refs {
		if ref.Ref == "" {
			return Use{}, nil, prompt, ErrRefInvalid
		}
		f, err := source.Describe(ctx, ref.Ref)
		if err != nil {
			return Use{}, nil, prompt, err
		}
		byID[f.ID] = f
		u.Bindings = append(u.Bindings, Binding{Field: f.ID, Env: ref.Env, Stdin: ref.Stdin, Prompt: ref.Prompt})
	}
	u, err = NormalizeUse(u)
	if err != nil {
		return Use{}, nil, prompt, err
	}
	fields := make([]Field, len(u.Bindings))
	for i, b := range u.Bindings {
		fields[i] = byID[b.Field]
	}
	return u, fields, prompt, nil
}

// Active returns session grants first, ordered by expiry, creation and ID.
func selectGrant(grants []Grant, u Use, digest string) (Grant, []Field, error) {
	mismatch := false
	for _, g := range grants {
		if g.SessionID != u.SessionID || g.State != GrantActive {
			continue
		}
		fields := make([]Field, 0, len(u.Bindings))
		ids := map[FieldID]bool{}
		for _, b := range u.Bindings {
			idx := slices.IndexFunc(g.Fields, func(f Field) bool { return f.ID == b.Field })
			if idx < 0 {
				break
			}
			fields = append(fields, g.Fields[idx])
			ids[b.Field] = true
		}
		if len(fields) != len(u.Bindings) {
			continue
		}
		if g.Scope == ScopeSession || g.Scope == ScopeOnce && g.UseDigest == digest {
			return g, fields, nil
		}
		if !slices.ContainsFunc(g.Fields, func(f Field) bool { return !ids[f.ID] }) {
			mismatch = true
		}
	}
	if mismatch {
		return Grant{}, nil, ErrUseMismatch
	}
	return Grant{}, nil, ErrApprovalRequired
}
