package speccycle

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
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

type integrationCache struct {
	root, specDir, worktree, branch string
	recorded                        map[string]string
	facts                           integrationFacts
}

func (c *integrationCache) read(ctx context.Context, root, specDir string, run *checkpoint) integrationFacts {
	ref := "refs/heads/" + run.Branch
	head, err := repositoryCommand(ctx, root, "git", "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return integrationFacts{}
	}
	head = strings.TrimSpace(head)
	recorded := make(map[string]string)
	for id, part := range run.Parts {
		if part.Integrated != "" {
			recorded[id] = part.Integrated
		}
	}
	if c.root != root || c.specDir != specDir || c.worktree != run.Worktree || c.branch != run.Branch ||
		c.facts.Head != head || !c.facts.Available || !maps.Equal(c.recorded, recorded) {
		*c = integrationCache{
			root: root, specDir: specDir, worktree: run.Worktree, branch: run.Branch, recorded: recorded,
			facts: readIntegrationHistory(ctx, root, specDir, run.Branch, head, recorded),
		}
	}
	result := c.facts
	out, err := repositoryCommand(ctx, root, "git", "worktree", "list", "--porcelain", "-z")
	if err != nil {
		result.Available = false
		return result
	}
	path := integrationPath(out, ref, "")
	result.Path = cmp.Or(path, root)
	if path != "" {
		result.Conflicts, err = readIntegrationConflicts(ctx, path, ref)
		result.Available = result.Available && err == nil
	}
	return result
}

func readIntegrationHistory(
	ctx context.Context,
	root, specDir, branch, head string,
	recorded map[string]string,
) integrationFacts {
	result := integrationFacts{Path: root, Head: head}
	base := integrationBase(ctx, root, branch)
	if base == "" {
		return result
	}
	prefix := filepath.Base(specDir) + "/"
	landed, err := integrationLog(ctx, root, prefix, head, "--not", base)
	if err != nil {
		return result
	}
	if missingRecordedCommits(landed, recorded) {
		// The base may already contain this run. Only recover commits identified by its checkpoint.
		history, err := integrationLog(ctx, root, prefix, head)
		if err != nil {
			return result
		}
		landed = reconcileIntegrationLog(history, landed, recorded)
	}
	result.Available, result.Landed = true, landed
	return result
}

func integrationLog(ctx context.Context, path, prefix string, revisions ...string) ([]landedPart, error) {
	args := []string{
		"log", "--fixed-strings", "--grep", specSliceTrailer + prefix, "--no-show-signature",
		"--format=%H%x00%ct%x00%an%x00%s%x00%(trailers:key=Spec-Slice,valueonly,separator=%x1f)%x00",
		"--max-count=200",
	}
	args = append(args, revisions...)
	out, err := repositoryCommand(ctx, path, "git", append(args, "--")...)
	if err != nil {
		return nil, err
	}
	return parseIntegrationLog(out, prefix), nil
}

func missingRecordedCommits(landed []landedPart, recorded map[string]string) bool {
	for id, sha := range recorded {
		if !slices.ContainsFunc(landed, func(commit landedPart) bool {
			return commit.ID == id && strings.HasPrefix(commit.SHA, sha)
		}) {
			return true
		}
	}
	return false
}

func reconcileIntegrationLog(history, landed []landedPart, recorded map[string]string) []landedPart {
	unmerged := make(map[string]bool, len(landed))
	for _, commit := range landed {
		unmerged[commit.SHA] = true
	}
	return slices.DeleteFunc(history, func(commit landedPart) bool {
		sha := recorded[commit.ID]
		return !unmerged[commit.SHA] && (sha == "" || !strings.HasPrefix(commit.SHA, sha))
	})
}

func integrationBase(ctx context.Context, path, branch string) string {
	configured, err := repositoryCommand(ctx, path, "git", "config", "--get", "branch."+branch+".gh-merge-base")
	if err != nil {
		configured = ""
	}
	for _, ref := range []string{strings.TrimSpace(configured), "refs/remotes/origin/HEAD", "main", "master"} {
		if ref == "" {
			continue
		}
		out, err := repositoryCommand(ctx, path, "git", "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
		if sha := strings.TrimSpace(out); err == nil {
			return sha
		}
	}
	return ""
}

func readIntegrationConflicts(ctx context.Context, path, ref string) ([]string, error) {
	branch, err := repositoryCommand(ctx, path, "git", "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(branch) != ref {
		return nil, errors.New("integration checkout changed branches")
	}
	out, err := repositoryCommand(
		ctx, path, "git", "-c", "core.fsmonitor=false", "diff",
		"--no-ext-diff", "--name-only", "--diff-filter=U", "-z", "--",
	)
	if err != nil {
		return nil, err
	}
	var conflicts []string
	for filename := range strings.SplitSeq(out, "\x00") {
		if filename != "" && len(conflicts) < maxParts {
			conflicts = append(conflicts, clip(filename))
		}
	}
	return conflicts, nil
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
		return "", fmt.Errorf("start %s command: %w", name, err)
	}
	if err := procutil.RegisterCommandProcessGroup(cmd); err != nil {
		return "", errors.Join(err, procutil.KillCommandProcessGroupAndWait(cmd, time.Second), cmd.Wait())
	}
	defer func() { retErr = errors.Join(retErr, procutil.ReleaseCommandProcessGroup(cmd)) }()
	if err := cmd.Wait(); err != nil {
		return out.data.String(), fmt.Errorf("wait for %s command: %w", name, err)
	}
	return out.data.String(), nil
}

const forgeOpen = "OPEN"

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
	MergedAt                               time.Time
	StatusCheckRollup                      []forgeCheck
	LatestReviews                          []forgeReview
}

type forgeKey struct {
	dir    string
	number int
}

type forgeEntry struct {
	pr            forgePR
	readAt, until time.Time
	failures      int
}

// unavailable marks only the caller's copy. A live waiter can refresh immediately.
func (entry forgeEntry) unavailable() forgeEntry {
	entry.failures = max(1, entry.failures)
	return entry
}

type forgeCache struct {
	flights map[forgeKey]chan struct{}
	mu      sync.Mutex
	entries map[forgeKey]forgeEntry
	refresh forgeRefreshOptions
}

// Each cache owns its schedule. Unset intervals use the default for that step.
type forgeRefreshOptions struct {
	openTTL     time.Duration
	terminalTTL time.Duration
	retryDelays [4]time.Duration
}

func (o forgeRefreshOptions) withDefaults() forgeRefreshOptions {
	if o.openTTL <= 0 {
		o.openTTL = time.Minute
	}
	if o.terminalTTL <= 0 {
		o.terminalTTL = time.Hour
	}
	for i, delay := range [...]time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute} {
		if o.retryDelays[i] <= 0 {
			o.retryDelays[i] = delay
		}
	}
	return o
}

func (c *forgeCache) last(key forgeKey) forgeEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.entries[key]
}

// A canceled owner closes its channel without updating the entry. A waiting
// caller must check freshness again before it uses the result.
func (c *forgeCache) begin(ctx context.Context, key forgeKey) (forgeEntry, chan struct{}) {
	for {
		c.mu.Lock()
		entry := c.entries[key]
		if time.Now().Before(entry.until) {
			c.mu.Unlock()
			return entry, nil
		}
		if ctx.Err() != nil {
			c.mu.Unlock()
			return entry.unavailable(), nil
		}
		done := c.flights[key]
		if done == nil {
			if c.flights == nil {
				c.flights = make(map[forgeKey]chan struct{})
			}
			done = make(chan struct{})
			c.flights[key] = done
			c.mu.Unlock()
			return entry, done
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return entry.unavailable(), nil
		case <-done:
		}
	}
}

func (c *forgeCache) read(ctx context.Context, key forgeKey, path string) forgeEntry {
	if path == "" || key.number < 1 {
		return forgeEntry{}
	}
	entry, done := c.begin(ctx, key)
	if done == nil {
		return entry
	}
	var pr forgePR
	out, err := repositoryCommand(ctx, path, "gh", "pr", "view", strconv.Itoa(key.number),
		"--json", "url,state,headRefOid,isDraft,reviewDecision,statusCheckRollup,latestReviews,mergedAt")
	if err != nil || json.Unmarshal([]byte(out), &pr) != nil {
		pr = forgePR{}
	}
	return c.finish(ctx, key, done, pr)
}

func (c *forgeCache) finish(ctx context.Context, key forgeKey, done chan struct{}, pr forgePR) forgeEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer close(done)
	delete(c.flights, key)
	entry := c.entries[key]
	if ctx.Err() != nil {
		return entry.unavailable()
	}
	entry.update(pr, time.Now(), c.refresh)
	if c.entries == nil {
		c.entries = make(map[forgeKey]forgeEntry)
	}
	c.entries[key] = entry
	return entry
}

func (entry *forgeEntry) update(pr forgePR, now time.Time, options forgeRefreshOptions) {
	refresh := options.withDefaults()
	switch pr.State {
	case forgeOpen, "MERGED", "CLOSED":
		entry.pr, entry.readAt, entry.failures = pr, now, 0
		delay := refresh.openTTL
		if pr.State != forgeOpen {
			delay = refresh.terminalTTL
		}
		entry.until = now.Add(delay)
	default:
		entry.failures = min(entry.failures+1, len(refresh.retryDelays))
		entry.until = now.Add(refresh.retryDelays[entry.failures-1])
	}
}

func httpsLink(label, raw string) *contracts.PanelLink {
	target, err := url.Parse(raw)
	if err != nil || target.Scheme != "https" || target.Hostname() == "" || target.User != nil ||
		strings.ContainsAny(raw, "\\\t\r\n") || strings.TrimSpace(raw) != raw {
		return nil
	}
	return &contracts.PanelLink{Label: label, URL: raw}
}
