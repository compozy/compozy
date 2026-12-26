package extensionpkg

import (
	"slices"
	"strconv"
	"strings"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/worktree"
)

// GitHubForgeName is the bundled provider that accepts an owner-qualified fork head.
const GitHubForgeName = "forge-github"

var errForgeTargetChanged = &ForgeProviderError{cause: "pr_identity_changed"}

type forgePullDispatch struct {
	remotes []string
	head    string
	parent  string
}

func (d forgePullDispatch) matches(number int, rawURL string) bool {
	return d.parent == "" || strings.EqualFold(rawURL, d.parent+"/pull/"+strconv.Itoa(number))
}

func bundledFork(winner, provider, owner string) bool {
	return winner == GitHubForgeName && provider == "github" && owner != ""
}

func matchesForgePlan(caps extensioncontract.ForgeCapabilitiesResponse, plan *worktree.ForgeCapabilities) bool {
	if plan == nil || !bundledFork(plan.Winner, plan.Provider, plan.HeadOwner) &&
		!bundledFork(caps.Winner, caps.Provider, caps.HeadOwner) {
		return true
	}
	return plan.Winner == caps.Winner && plan.Provider == caps.Provider &&
		strings.EqualFold(plan.BaseRepository, caps.BaseRepository) && strings.EqualFold(plan.HeadOwner, caps.HeadOwner)
}

// Keep discovery on the original remotes. Send the selected parent and fork owner
// together so a provider restart cannot make the origin the base of this call.
func forgePullTarget(
	caps extensioncontract.ForgeCapabilitiesResponse,
	plan *worktree.ForgeCapabilities,
	remotes []string,
	head string,
) (forgePullDispatch, error) {
	if !matchesForgePlan(caps, plan) {
		return forgePullDispatch{}, errForgeTargetChanged
	}
	if !bundledFork(caps.Winner, caps.Provider, caps.HeadOwner) {
		return forgePullDispatch{remotes: remotes, head: head}, nil
	}
	if len(remotes) < 2 || !strings.EqualFold(caps.ServedRemote, "https://github.com/"+caps.BaseRepository) ||
		strings.ContainsAny(caps.HeadOwner, "/: \t\r\n") {
		return forgePullDispatch{}, errForgeTargetChanged
	}
	parent, err := worktree.NormalizeRepoKey(caps.ServedRemote)
	if err != nil || !slices.ContainsFunc(remotes[1:], func(remote string) bool {
		key, parseErr := worktree.NormalizeRepoKey(remote)
		return parseErr == nil && key == parent
	}) {
		return forgePullDispatch{}, errForgeTargetChanged
	}
	if owner, branch, qualified := strings.Cut(head, ":"); qualified {
		if !strings.EqualFold(owner, caps.HeadOwner) || branch == "" || strings.Contains(branch, ":") {
			return forgePullDispatch{}, errForgeTargetChanged
		}
		head = branch
	}
	return forgePullDispatch{
		remotes: []string{caps.ServedRemote}, head: caps.HeadOwner + ":" + head, parent: caps.ServedRemote,
	}, nil
}
