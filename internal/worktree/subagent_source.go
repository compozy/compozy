package worktree

import (
	"context"
	"errors"
	"strings"
)

var ErrSubagentSubmodule = errors.New("worktree: a submodule changed")

type SubagentSource struct {
	Head             string
	UncommittedFiles int
	Candidates       []string
}

// An empty head selects the current checkout, including a detached HEAD.
func (s *Service) InspectSubagentSource(ctx context.Context, path, head string) (SubagentSource, error) {
	git, err := s.moveGit(path)
	if err != nil {
		return SubagentSource{}, err
	}
	open, err := git.moveOperationOpen(ctx, "MERGE_HEAD")
	if err != nil {
		return SubagentSource{}, err
	}
	if open {
		return SubagentSource{}, ErrMoveOperationInProgress
	}
	if _, err := s.MoveOrigin(ctx, path); err != nil {
		return SubagentSource{}, err
	}
	changes := subagentChanges{}
	if err := s.readGitRecords(ctx, path, changes.statusRecord,
		"status", "--porcelain=v2", "--branch", "--untracked-files=all", "--ignore-submodules=none", "-z",
	); err != nil {
		return SubagentSource{}, err
	}
	status, err := changes.decoder.finish()
	if err != nil {
		return SubagentSource{}, err
	}
	if head == "" {
		head = status.HeadSHA
	}
	if err := git.requireCommit(ctx, head); err != nil {
		return SubagentSource{}, err
	}
	if err := changes.checkHistory(ctx, git, head); err != nil {
		return SubagentSource{}, err
	}
	candidates, err := git.subagentCandidates(ctx, head)
	if err != nil {
		return SubagentSource{}, err
	}
	return SubagentSource{Head: head, UncommittedFiles: status.DirtyFiles, Candidates: candidates}, nil
}

func (g moveGit) subagentCandidates(ctx context.Context, head string) ([]string, error) {
	// A remote tip can advance past the fork point before the target fetches.
	history, err := g.run(ctx, "rev-list", "--boundary", head, "--not", "--remotes=origin", "--")
	if err != nil {
		return nil, err
	}
	candidates := []string{head}
	for line := range strings.FieldsSeq(history) {
		candidates = append(candidates, strings.TrimPrefix(line, "-"))
	}
	estimate, err := g.moveHistory(ctx, head, candidates)
	return estimate.Candidates, err
}

type subagentChanges struct {
	decoder statusV2Decoder
	paths   strings.Builder
}

func (c *subagentChanges) statusRecord(raw []byte) error {
	source := c.decoder.renameSource
	if err := c.decoder.record(raw); err != nil {
		return err
	}
	if len(raw) == 0 || !source && raw[0] == '#' {
		return nil
	}
	if source {
		c.addPath(string(raw))
		return nil
	}
	// The last field can contain spaces, tabs or newlines.
	var fields int
	switch raw[0] {
	case '?':
		c.addPath(string(raw[2:]))
		return nil
	case '1':
		fields = 9
	case '2':
		fields = 10
	case 'u':
		fields = 11
	default:
		return ErrStatusUnreadable
	}
	parts := strings.SplitN(string(raw), " ", fields)
	if len(parts) != fields {
		return ErrStatusUnreadable
	}
	if strings.HasPrefix(parts[2], "S") || parts[3] == gitModeLink || parts[4] == gitModeLink {
		return ErrSubagentSubmodule
	}
	c.addPath(parts[fields-1])
	return nil
}

func (c *subagentChanges) addPath(path string) {
	c.paths.WriteString(path)
	c.paths.WriteByte(0)
}

func (c *subagentChanges) checkHistory(ctx context.Context, git moveGit, head string) error {
	changes, err := git.run(ctx, "log", "--raw", "-z", "--no-abbrev", "--format=", "--no-renames",
		"--root", "--diff-merges=first-parent", "--ignore-submodules=none", head, "--not", "--remotes=origin", "--")
	if err != nil {
		return err
	}
	for changes != "" {
		record, rest, ok := strings.Cut(changes, "\x00")
		if !ok {
			return ErrStatusUnreadable
		}
		fields := strings.Fields(record)
		if len(fields) == 0 {
			changes = rest
			continue
		}
		if len(fields) != 5 {
			return ErrStatusUnreadable
		}
		if fields[0] == ":"+gitModeLink || fields[1] == gitModeLink {
			return ErrSubagentSubmodule
		}
		path, remaining, ok := strings.Cut(rest, "\x00")
		if !ok {
			return ErrStatusUnreadable
		}
		c.addPath(path)
		changes = remaining
	}
	if c.paths.Len() == 0 {
		return nil
	}
	if err := c.checkAttributes(ctx, git); err != nil {
		return err
	}
	// A committed LFS pointer can outlive the attribute that selected the filter.
	_, err = git.inspectUnpushedObjects(ctx, head)
	return err
}

func (c *subagentChanges) checkAttributes(ctx context.Context, git moveGit) error {
	attrs, err := git.withInput(c.paths.String()).run(ctx, "check-attr", "-z", "--stdin", "filter")
	if err != nil {
		return err
	}
	for attrs != "" {
		_, rest, _ := strings.Cut(attrs, "\x00")
		_, rest, _ = strings.Cut(rest, "\x00")
		value, remaining, ok := strings.Cut(rest, "\x00")
		if !ok {
			return ErrStatusUnreadable
		}
		if value == "lfs" {
			return ErrMoveLFSUnpushed
		}
		attrs = remaining
	}
	return nil
}
