package worktree

import (
	"context"
	"fmt"
	"strings"
)

// Always name the recorded destination and one branch. Operator upstream and
// push.default configuration cannot widen a managed delivery's side effects.
func (s *Service) pushManagedDelivery(ctx context.Context, j *managedDeliveryJournal) (ExitStepResult, error) {
	step := ExitStepResult{
		Phase:    ExitPhasePush,
		State:    exitStepCompleted,
		SHA:      j.Head,
		Upstream: "origin/" + j.Item.Branch,
	}
	ref := "refs/heads/" + j.Item.Branch
	urls, err := s.deliveryGitValue(ctx, j.Item, "remote", "get-url", "--push", "--all", "origin")
	if err != nil {
		return step, err
	}
	if len(j.RemoteURLs) != 1 || !deliveryDestinationMatches(urls, j.RemoteURLs[0]) {
		return step, refusal(
			ErrSafetyCheckFailed,
			"Managed delivery requires one identical fetch and push destination.",
		)
	}
	destination := urls
	remote, err := s.deliveryRemoteHead(ctx, j.Item, destination, ref)
	if err != nil {
		return step, err
	}
	if remote != "" {
		fields := strings.Fields(remote)
		if len(fields) != 2 || fields[1] != ref {
			return step, ErrSafetyCheckFailed
		}
		if fields[0] == j.Head {
			return step, nil
		}
	}
	if stdout, stderr, err := s.runDeliveryGit(
		ctx, j.Item.Path, nil, string(ExitPhasePush), "--porcelain", destination, j.Head+":"+ref,
	); err != nil {
		if deliveryPushDeclined(stdout, err) {
			return step, refusal(ErrSafetyCheckFailed, exitCommandOutput(stdout, stderr, err))
		}
		return step, resumableDeliveryError(err)
	}
	remote, err = s.deliveryRemoteHead(ctx, j.Item, destination, ref)
	if err != nil {
		return step, err
	}
	if remote != j.Head+"\t"+ref {
		return step, refusal(ErrSafetyCheckFailed, "Pushed branch does not match delivery HEAD.")
	}
	return step, nil
}

// deliveryDestinationMatches compares the push URL of Git with the recorded URL. A recorded URL has no user part, and
// an SSH URL needs its user name, for example ssh://git@ssh.github.com:443/acme/repo.git.
func deliveryDestinationMatches(current, recorded string) bool {
	return current == recorded ||
		strings.HasPrefix(recorded, sshTransport+"://") && sanitizeGitRemote(current) == recorded
}

// deliveryRemoteHead reads one branch of the remote, so the network sets its duration.
func (s *Service) deliveryRemoteHead(ctx context.Context, item Worktree, destination, ref string) (string, error) {
	output, _, err := s.runDeliveryGit(ctx, item.Path, nil, "ls-remote", "--heads", destination, ref)
	if err != nil {
		return "", resumableDeliveryError(err)
	}
	return strings.TrimSpace(string(output)), nil
}

// resumableDeliveryError reports a command that did not complete with the remote. The journal keeps its phase,
// and a replay reads the remote branch again before it pushes.
func resumableDeliveryError(err error) error {
	return fmt.Errorf("the delivery is not complete; submit the same delivery ID again to continue: %w", err)
}

// deliveryPushDeclined reports a push that the remote or the pre-push hook refused. Git then exits with status 1.
// The remote reports the refused branch. The hook stops Git before the report, which ends with "Done". A report
// without a refused branch, or with a branch that got no answer, is a lost connection.
func deliveryPushDeclined(stdout []byte, err error) bool {
	if !gitAnswered(err) || !gitExitedWithCode(err, 1) {
		return false
	}
	reported := false
	for line := range strings.Lines(string(stdout)) {
		line = strings.TrimSpace(line)
		fields := strings.Split(line, "\t")
		failed := len(fields) == 3 && fields[0] == "!"
		if failed && (strings.HasPrefix(fields[2], "[rejected]") || strings.HasPrefix(fields[2], "[remote rejected]")) {
			return true
		}
		reported = reported || failed || line == "Done"
	}
	return !reported
}
