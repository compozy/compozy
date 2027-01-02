package worktree

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

const delegationRefPrefix = "refs/compozy/delegations/"

// PinRepositoryIdentity identifies the shared Git directory, including for a linked checkout.
func (s *Service) PinRepositoryIdentity(ctx context.Context, root string) (string, error) {
	common, err := s.commonDir(ctx, root)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(common)
	if err != nil {
		return "", err
	}
	if id, ok := cloneIdentity(info); ok {
		return fmt.Sprintf("%d:%d", id.dev, id.ino), nil
	}
	return s.RepositoryKey(ctx, root)
}

type SubagentPreparation struct {
	MovePrerequisites
	NeedsBundle bool
}

// The journal owns the first answer and the pins until start or cancellation.
func (s *Service) PrepareSubagent(
	ctx context.Context, ws Workspace, id, head string, candidates []string,
) (SubagentPreparation, error) {
	git, err := s.moveGit(ws.Root)
	if err != nil {
		return SubagentPreparation{}, err
	}
	prefix, err := git.privateRef(ctx, delegationRefPrefix, id)
	if err != nil {
		return SubagentPreparation{}, err
	}
	offered := append([]string{head}, candidates...)
	for _, oid := range offered {
		if !moveOID(oid) || len(oid) != len(head) {
			return SubagentPreparation{}, ErrRefInvalid
		}
	}
	answer, err := s.CheckMovePrerequisites(ctx, ws, offered)
	if err != nil {
		return SubagentPreparation{}, err
	}
	if err := git.pinCommits(ctx, prefix, answer.KnownCommits); err != nil {
		return SubagentPreparation{}, err
	}
	return SubagentPreparation{
		MovePrerequisites: answer, NeedsBundle: !slices.Contains(answer.KnownCommits, head),
	}, nil
}

func (g moveGit) pinCommits(ctx context.Context, prefix string, commits []string) error {
	if len(commits) == 0 {
		return nil
	}
	var commands strings.Builder
	for _, oid := range commits {
		fmt.Fprintf(&commands, "update %s/%s %s\n", prefix, oid, oid)
	}
	return g.withInput(commands.String()).command(ctx, "update-ref", "--no-deref", "--stdin")
}

// PinSubagentCommit retains a base or a frozen result until the journal releases it.
func (s *Service) PinSubagentCommit(ctx context.Context, path, id, head string) error {
	git, err := s.moveGit(path)
	if err != nil {
		return err
	}
	prefix, err := git.privateRef(ctx, delegationRefPrefix, id)
	if err != nil {
		return err
	}
	if err := git.requireCommit(ctx, head); err != nil {
		return err
	}
	return git.pinCommits(ctx, prefix, []string{head})
}

func (s *Service) DropSubagentPins(ctx context.Context, path, id string) error {
	git, err := s.moveGit(path)
	if err != nil {
		return err
	}
	prefix, err := git.privateRef(ctx, delegationRefPrefix, id)
	if err != nil {
		return err
	}
	refs, err := git.run(ctx, "for-each-ref", "--format=%(refname)", prefix+"/")
	if err != nil {
		return err
	}
	var commands strings.Builder
	for ref := range strings.FieldsSeq(refs) {
		oid, ok := strings.CutPrefix(ref, prefix+"/")
		if !ok || !moveOID(oid) {
			return ErrRefInvalid
		}
		fmt.Fprintf(&commands, "delete %s %s\n", ref, oid)
	}
	if commands.Len() == 0 {
		return nil
	}
	return git.withInput(commands.String()).command(ctx, "update-ref", "--no-deref", "--stdin")
}

func (s *Service) ImportSubagentStart(
	ctx context.Context, ws Workspace, id, expected string, bundle GitBundle, limit int64,
) error {
	git, err := s.moveGit(ws.Root)
	if err != nil {
		return err
	}
	prefix, err := git.privateRef(ctx, delegationRefPrefix, id)
	if err != nil {
		return err
	}
	if err := git.importSubagentBundle(ctx, bundle, expected, limit); err != nil {
		return err
	}
	return git.pinCommits(ctx, prefix, []string{expected})
}

// The target checks the grant before it runs deferred setup.
func (s *Service) CreateSubagentWorktree(
	ctx context.Context, workspaceID, head string, opts CreateOptions,
) (*Worktree, error) {
	if !moveOID(head) || opts.ExistingBranch != "" || opts.DonorPath != "" {
		return nil, ErrRefInvalid
	}
	opts.BaseRef, opts.DeferSetup = head, true
	return s.Create(ctx, workspaceID, opts)
}

type SubagentReturnState string

const (
	SubagentReturnPending   SubagentReturnState = "pending"
	SubagentReturnReturned  SubagentReturnState = "returned"
	SubagentReturnNoCommits SubagentReturnState = "no_commits"
	SubagentReturnTooLarge  SubagentReturnState = "too_large"
	SubagentReturnFailed    SubagentReturnState = "failed"
)

type SubagentReturn struct {
	Base, Head                string
	Commits, UncommittedFiles int
	ChangedFiles              []string
	State                     SubagentReturnState
}

// Persist these facts before export. The bundle excludes the starting commit.
func (s *Service) InspectSubagentReturn(ctx context.Context, path, base string) (SubagentReturn, error) {
	git, err := s.moveGit(path)
	if err != nil {
		return SubagentReturn{}, err
	}
	if err := git.requireCommit(ctx, base); err != nil {
		return SubagentReturn{}, err
	}
	status, _, err := s.readCheckoutStatus(ctx, path, nil)
	if err != nil {
		return SubagentReturn{}, err
	}
	result := SubagentReturn{
		Base: base, Head: status.HeadSHA, UncommittedFiles: status.DirtyFiles, State: SubagentReturnPending,
	}
	if !moveOID(result.Head) {
		return SubagentReturn{}, ErrRefInvalid
	}
	count, err := git.value(ctx, "rev-list", "--count", base+".."+result.Head, "--")
	if err != nil {
		return SubagentReturn{}, err
	}
	result.Commits, err = strconv.Atoi(count)
	if err != nil {
		return SubagentReturn{}, err
	}
	if result.Commits == 0 {
		result.State = SubagentReturnNoCommits
		return result, nil
	}
	result.ChangedFiles, err = git.changedPaths(ctx, base, result.Head)
	return result, err
}

type SubagentMerge string

const (
	SubagentMergeClean     SubagentMerge = "clean"
	SubagentMergeConflicts SubagentMerge = "conflicts"
	SubagentMergeUnknown   SubagentMerge = "unknown"
)

func (s *Service) CheckSubagentMerge(ctx context.Context, path, head string) SubagentMerge {
	git, err := s.moveGit(path)
	if err != nil || !moveOID(head) {
		return SubagentMergeUnknown
	}
	output, err := git.run(ctx, "merge-tree", "--write-tree", "HEAD", head)
	tree, _, _ := strings.Cut(output, "\n")
	if !moveOID(tree) {
		return SubagentMergeUnknown
	}
	switch {
	case err == nil:
		return SubagentMergeClean
	case gitAnswered(err) && gitExitedWithCode(err, 1):
		return SubagentMergeConflicts
	default:
		return SubagentMergeUnknown
	}
}
