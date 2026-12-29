package cli

import (
	"fmt"
	"strings"

	"github.com/aymanbagabas/go-udiff"
	"github.com/compozy/compozy/internal/api/contract"
)

// Edit review change kinds and the review kind, as the daemon reports them.
const (
	skillReviewKindEdit  = "edit"
	skillChangeAdded     = "added"
	skillChangeRemoved   = "removed"
	skillChangeModified  = "modified"
	skillChangeUnchanged = cliUnchangedKey
	skillDiffNoFile      = "/dev/null"
)

// agentSkillEditText renders an edit review's base counts, change counts and a unified diff of every
// added, removed or modified text file. Binary contents are represented by name and size.
func agentSkillEditText(text *strings.Builder, review contract.AgentSkillReviewPayload) {
	proposed, base := review.RunsAutomatically, review.BaseRunsAutomatically
	if base == nil {
		base = &contract.AgentSkillAutomaticContents{}
	}
	fmt.Fprintf(text, humanLabel("Runs automatically: %s (base: %s)\n"),
		automaticSkillRunText(proposed), automaticSkillRunText(*base))
	fmt.Fprintf(
		text,
		humanLabel("Supporting scripts: %s (base: %s)\n"),
		OutputHuman.count(proposed.Scripts),
		OutputHuman.count(base.Scripts),
	)
	if review.Problem != "" {
		fmt.Fprintf(text, humanLabel("Problem: %s\n"), humanState("skill_problem.", review.Problem))
	}
	counts := map[string]int{}
	for _, change := range review.Changes {
		counts[change.Change]++
	}
	fmt.Fprintf(
		text,
		humanLabel("Files: %s, %s, %s\n"),
		humanQuantity(int64(counts[skillChangeModified]), "1 modified", "%s modified"),
		humanQuantity(int64(counts[skillChangeAdded]), "1 added", "%s added"),
		humanQuantity(int64(counts[skillChangeRemoved]), "1 removed", "%s removed"),
	)
	files := make(map[string]string, len(review.Files))
	for _, file := range review.Files {
		files[file.Path] = file.Content
	}
	bases := make(map[string]contract.AgentSkillBaseFile, len(review.BaseFiles))
	for _, file := range review.BaseFiles {
		bases[file.Path] = file
	}
	for _, change := range review.Changes {
		if change.Change == skillChangeUnchanged {
			continue
		}
		before := bases[change.Path]
		after, hasProposedText := files[change.Path]
		from, to := "a/"+change.Path, "b/"+change.Path
		if before.Redacted && change.Change == skillChangeModified {
			fmt.Fprintf(
				text,
				humanLabel("%s: The diff may hide changes to redacted text in the installed file.\n"),
				change.Path,
			)
		}
		if before.Binary {
			fmt.Fprintf(
				text,
				humanLabel("Binary file %s (%s) %s\n"),
				change.Path,
				humanBytes(before.Size),
				humanLabel(change.Change),
			)
			if !hasProposedText {
				continue
			}
			from = skillDiffNoFile
		}
		switch change.Change {
		case skillChangeAdded:
			from = skillDiffNoFile
		case skillChangeRemoved:
			to, after = skillDiffNoFile, ""
		}
		diff := udiff.Unified(from, to, before.Content, after)
		if diff == "" {
			fmt.Fprintf(text, humanLabel("File %s %s\n"), change.Path, humanLabel(change.Change))
			continue
		}
		text.WriteString(diff)
	}
}
