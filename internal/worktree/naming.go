package worktree

import (
	"cmp"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"

	"github.com/compozy/compozy/internal/searchtext"
)

const fallbackSlug = "worktree"

var (
	nonSlugCharacter = regexp.MustCompile(`[^a-z0-9]+`)
	repeatedDash     = regexp.MustCompile(`-+`)
	nameAdjectives   = []string{"calm", "bright", "swift", "steady", "clear", "bold"}
	nameNouns        = []string{"badger", "falcon", "otter", "heron", "lynx", "wren"}
)

type DerivedNames struct {
	Branch    string
	Directory string
}

func SanitizeName(value string) string {
	return cmp.Or(nameSlug(value), fallbackSlug)
}

// nameSlug keeps the letter under each accent. It is empty when value has no Latin letter or digit.
func nameSlug(value string) string {
	slug := nonSlugCharacter.ReplaceAllString(searchtext.Fold(value), "-")
	slug = repeatedDash.ReplaceAllString(slug, "-")
	return strings.Trim(slug, "-")
}

// projectDirectory names the folder that holds the worktrees of one project. A project whose name
// has no Latin letter or digit uses its id, so that two of these projects do not share one folder.
func projectDirectory(workspace Workspace) string {
	return cmp.Or(nameSlug(workspace.Name), SanitizeName(workspace.ID))
}

func DeriveNames(value string) DerivedNames {
	slug := SanitizeName(value)
	return DerivedNames{Branch: slug, Directory: slug}
}

func discoveredLabel(entry GitWorktree) string {
	if branch := strings.TrimSpace(entry.Branch); branch != "" {
		return SanitizeName(branch)
	}
	sha := strings.TrimSpace(entry.HeadSHA)
	if len(sha) > 8 {
		sha = sha[:8]
	}
	return SanitizeName("detached-" + sha)
}

func GenerateName(taken func(string) bool) string {
	// #nosec G404 -- This selects a readable label, not a credential.
	pair := rand.IntN(len(nameAdjectives) * len(nameNouns))
	return availableName(pair, taken)
}

func availableName(pair int, taken func(string) bool) string {
	base := nameAdjectives[pair/len(nameNouns)] + "-" + nameNouns[pair%len(nameNouns)]
	if taken == nil || !taken(base) {
		return base
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s-%d", base, suffix)
		if !taken(candidate) {
			return candidate
		}
	}
}

func RunBranchName(namespace, taskSlug, runID string) string {
	return namespace + RunWorktreeName(taskSlug, runID)
}

// RunWorktreeName returns the readable per-run name without its branch namespace.
func RunWorktreeName(taskSlug, runID string) string {
	digest := sha256.Sum256([]byte(strings.TrimSpace(runID)))
	suffix := fmt.Sprintf("%x", digest[:4])
	return SanitizeName(taskSlug) + "-" + suffix
}

func ReclamationEligible(branch, recordedNamespace string, createdBranch bool) bool {
	return createdBranch && recordedNamespace != "" && strings.HasPrefix(branch, recordedNamespace)
}

// NewID returns a fresh worktree id for CreateOptions.ID.
func NewID() (string, error) {
	return generateID("wt")
}

func generateID(prefix string) (string, error) {
	var entropy [8]byte
	if _, err := cryptorand.Read(entropy[:]); err != nil {
		return "", fmt.Errorf("worktree: generate %s id: %w", prefix, err)
	}
	return prefix + "_" + hex.EncodeToString(entropy[:]), nil
}
