package swarm

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/worktree"
)

func readWorktreeReport(ctx context.Context, db *swarmStore, a actor) (worktreeReport, error) {
	var path, base string
	var result worktreeReport
	err := db.QueryRowContext(ctx, `SELECT COALESCE(worktree_path, ''), COALESCE(base_commit, ''),
		COALESCE(branch, '') FROM members WHERE swarm_id = ? AND name = ?`, a.swarmID, a.name).
		Scan(&path, &base, &result.Branch)
	if err != nil || path == "" {
		return result, err
	}
	if err := inspectWorktreeReport(ctx, path, base, &result); err != nil {
		slog.WarnContext(ctx, "Swarm report worktree facts unavailable", "member", a.name, "error", err)
	}
	return result, nil
}

func inspectWorktreeReport(ctx context.Context, path, base string, report *worktreeReport) error {
	git, err := worktree.NewRealGitRunner(5 * time.Second)
	if err != nil {
		return err
	}
	out, _, err := git.Run(ctx, path, "-c", "core.fsmonitor=false", "status", "--porcelain=v2", "--branch", "-z")
	if err != nil {
		return err
	}
	status, err := worktree.ParseStatusV2(out)
	if err != nil {
		return err
	}
	report.Branch, report.Uncommitted = status.Branch, new(status.DirtyFiles)
	if base == "" {
		return nil
	}
	out, _, err = git.Run(ctx, path, "rev-list", "--count", "--end-of-options", base+".."+status.HeadSHA)
	if err != nil {
		return err
	}
	ahead, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return fmt.Errorf("parse worktree commits ahead: %w", err)
	}
	report.Ahead = new(ahead)
	return nil
}
