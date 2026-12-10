package speccycle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const specSliceTrailer = "Spec-Slice: "

type landedPart struct {
	ID, SHA, Title, Author string
	At                     time.Time
}

type integrationFacts struct {
	Path, Head string
	Landed     []landedPart
	Conflicts  []string
	Available  bool
}

func readIntegration(ctx context.Context, binding attachment, run checkpoint) integrationFacts {
	if run.Branch == "" {
		return integrationFacts{}
	}
	ref := "refs/heads/" + run.Branch
	path := binding.Root
	if out, err := repositoryCommand(ctx, binding.Root, "git", "worktree", "list", "--porcelain", "-z"); err == nil {
		path = integrationPath(out, ref, path)
	}
	head, err := repositoryCommand(ctx, path, "git", "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return integrationFacts{}
	}
	result := integrationFacts{Path: path, Head: strings.TrimSpace(head)}
	trailer := specSliceTrailer + filepath.Base(binding.SpecDir) + "/"
	log, err := repositoryCommand(
		ctx,
		path,
		"git",
		"log",
		"--fixed-strings",
		"--grep",
		trailer,
		"--no-show-signature",
		"--format=%H%x00%ct%x00%an%x00%s%x00%(trailers:key=Spec-Slice,valueonly,separator=%x1f)%x00",
		"--max-count=200",
		ref,
		"--",
	)
	result.Available = err == nil
	if result.Available {
		result.Landed = parseIntegrationLog(log, strings.TrimPrefix(trailer, specSliceTrailer))
	}
	if path != binding.Root || currentBranch(ctx, path) == ref {
		if out, err := repositoryCommand(
			ctx,
			path,
			"git",
			"-c",
			"core.fsmonitor=false",
			"diff",
			"--no-ext-diff",
			"--name-only",
			"--diff-filter=U",
			"-z",
			"--",
		); err == nil {
			for filename := range strings.SplitSeq(out, "\x00") {
				if filename != "" && len(result.Conflicts) < maxParts {
					result.Conflicts = append(result.Conflicts, clip(filename))
				}
			}
		}
	}
	return result
}

func currentBranch(ctx context.Context, path string) string {
	out, err := repositoryCommand(ctx, path, "git", "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func integrationPath(porcelain, ref, fallback string) string {
	for record := range strings.SplitSeq(porcelain, "\x00\x00") {
		var path, branch string
		for field := range strings.SplitSeq(record, "\x00") {
			if value, ok := strings.CutPrefix(field, "worktree "); ok {
				path = value
			}
			if value, ok := strings.CutPrefix(field, "branch "); ok {
				branch = value
			}
		}
		if branch == ref && filepath.IsAbs(path) {
			return path
		}
	}
	return fallback
}

func parseIntegrationLog(output, trailerPrefix string) []landedPart {
	fields := strings.Split(output, "\x00")
	var commits []landedPart
	for i := 0; i+4 < len(fields); i += 5 {
		sha, at, author, title, trailers := fields[i], fields[i+1], fields[i+2], fields[i+3], fields[i+4]
		seconds, err := strconv.ParseInt(at, 10, 64)
		sha = strings.TrimSpace(sha)
		if err != nil || sha == "" || strings.TrimSpace(author) == "" || strings.TrimSpace(title) == "" {
			continue
		}
		for trailer := range strings.SplitSeq(trailers, "\x1f") {
			id, ok := strings.CutPrefix(strings.TrimSpace(trailer), trailerPrefix)
			if ok && partID.MatchString(id) {
				commits = append(commits, landedPart{
					ID: id, SHA: sha, Title: clip(title), Author: clip(author), At: time.Unix(seconds, 0),
				})
				break
			}
		}
	}
	slices.Reverse(commits)
	return commits
}

type limitedOutput struct {
	data bytes.Buffer
}

func (b *limitedOutput) Write(data []byte) (int, error) {
	const limit = 1 << 20
	if len(data) > limit-b.data.Len() {
		return 0, errors.New("repository command output exceeded 1 MiB")
	}
	return b.data.Write(data)
}

func repositoryCommand(ctx context.Context, dir, name string, args ...string) (output string, retErr error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// Callers choose git or gh and pass read-only subcommands with separate arguments.
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204
	cmd.Dir = dir
	cmd.Env = append(slices.DeleteFunc(cmd.Environ(), func(value string) bool {
		return strings.HasPrefix(value, "GIT_") || strings.HasPrefix(value, "GH_REPO=")
	}), "GIT_OPTIONAL_LOCKS=0", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
	cmd.Stdin, cmd.Stderr = nil, io.Discard
	cmd.WaitDelay = time.Second
	procutil.ConfigureCommandProcessGroup(cmd)
	cmd.Cancel = func() error { return procutil.SignalCommandProcessGroup(cmd, syscall.SIGKILL) }
	var out limitedOutput
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		return "", err
	}
	if err := procutil.RegisterCommandProcessGroup(cmd); err != nil {
		return "", errors.Join(err, procutil.KillCommandProcessGroupAndWait(cmd, time.Second), cmd.Wait())
	}
	defer func() { retErr = errors.Join(retErr, procutil.ReleaseCommandProcessGroup(cmd)) }()
	err := cmd.Wait()
	return out.data.String(), err
}

type forgeCheck struct {
	Name, Context, Status, State, Conclusion, WorkflowName string
	StartedAt, CompletedAt                                 time.Time
}

type forgeReview struct {
	Author struct {
		Login string
		IsBot bool `json:"is_bot"`
	}
	State string
}

type forgePR struct {
	URL, State, HeadRefOid, ReviewDecision string
	IsDraft                                bool
	StatusCheckRollup                      []forgeCheck
	LatestReviews                          []forgeReview
}

type forgeKey struct {
	dir    string
	number int
}

type forgeEntry struct {
	pr    forgePR
	until time.Time
}

type forgeCache struct {
	mu      sync.Mutex
	entries map[forgeKey]forgeEntry
}

func (c *forgeCache) read(ctx context.Context, dir string, number int) forgePR {
	if dir == "" || number < 1 {
		return forgePR{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	key := forgeKey{dir, number}
	if entry := c.entries[key]; time.Now().Before(entry.until) {
		return entry.pr
	}
	if ctx.Err() != nil {
		return forgePR{}
	}
	var pr forgePR
	out, err := repositoryCommand(ctx, dir, "gh", "pr", "view", strconv.Itoa(number),
		"--json", "url,state,headRefOid,isDraft,reviewDecision,statusCheckRollup,latestReviews")
	if err != nil || json.Unmarshal([]byte(out), &pr) != nil {
		pr = forgePR{}
	}
	if c.entries == nil {
		c.entries = make(map[forgeKey]forgeEntry)
	}
	now := time.Now()
	for key, entry := range c.entries {
		if !now.Before(entry.until) {
			delete(c.entries, key)
		}
	}
	c.entries[key] = forgeEntry{pr: pr, until: now.Add(time.Minute)}
	return pr
}

func httpsLink(label, raw string) *contracts.PanelLink {
	target, err := url.Parse(raw)
	if err != nil || target.Scheme != "https" || target.Hostname() == "" || target.User != nil ||
		strings.ContainsAny(raw, "\\\t\r\n") || strings.TrimSpace(raw) != raw {
		return nil
	}
	return &contracts.PanelLink{Label: label, URL: raw}
}
