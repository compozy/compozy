package speccycle

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	needsInputTitle = "Needs your input"
	needsInputHelp  = "The conductor runs on its own. It stops here only for build plan approval, " +
		"a blocker it cannot solve, or merge authorization. Reply in the chat to continue."
	conductorNoticeHelp = "The conductor resolves file overlaps, review fixes and failed checks on its own. " +
		"Nothing here needs you."
	replyInChat = "Reply in the chat to continue."
)

// notice is one "Handled by conductor" card: work the conductor does without the operator.
type notice struct {
	tab, link, status    string
	kind, title, summary string
	live                 string
	since                time.Time
	details              []contracts.PanelBlock
}

// card renders the notice as a toned section. The Overview copy links to the owning tab.
func (n notice) card(withLink bool) contracts.PanelBlock {
	blocks := []contracts.PanelBlock{textBlock(n.summary)}
	if n.live != "" {
		blocks = append(blocks, panel.Banner(contracts.PanelBlock{Status: running, Text: n.live}))
	}
	if len(n.details) > 0 {
		blocks = append(blocks, details(n.details...))
	}
	if withLink {
		blocks = append(blocks, tabLink(n.tab, n.link))
	}
	return panel.Section(contracts.PanelBlock{
		Title: conductorNoticeTitle, Hint: conductorNoticeHelp, Tone: neutralTone, Status: n.status,
		Label: n.kind, Subtitle: n.title, Spans: timeSpans(n.since), Blocks: blocks,
	})
}

// needsInput renders one of the three operator stops as an attention card.
func needsInput(kind, title, reason string, extras ...contracts.PanelBlock) contracts.PanelBlock {
	var content []contracts.PanelBlock
	if reason != "" {
		content = append(content, textBlock(reason))
	}
	for i := range extras {
		if extras[i].Type != "" {
			content = append(content, extras[i])
		}
	}
	content = append(content, textBlock(replyInChat))
	return panel.Section(contracts.PanelBlock{
		Title: needsInputTitle, Hint: needsInputHelp, Tone: attention, Status: attention,
		Label: kind, Subtitle: title, Blocks: content,
	})
}

func timeSpans(at time.Time) []contracts.PanelSpan {
	if at.IsZero() {
		return nil
	}
	return []contracts.PanelSpan{{Type: "time", Text: at.UTC().Format(time.RFC3339)}}
}

// fact renders one technical fact as a label and a mono value.
func fact(label, value string) contracts.PanelBlock {
	return panel.Text(contracts.PanelBlock{Spans: []contracts.PanelSpan{
		{Type: "text", Text: label + " "}, {Type: "code", Text: value},
	}})
}

func (m *panelModel) partTitle(id string) string {
	for _, part := range m.parts {
		if part.ID == id {
			return part.Title
		}
	}
	return id
}

// repairLine names the builder that repairs a part while its session still works on it.
func (m *panelModel) repairLine(part, suffix string) string {
	if part == "" || m.source.Run.Parts[part].State != "repairing" {
		return ""
	}
	return "Builder repairing " + m.partTitle(part) + suffix
}

func (m *panelModel) deriveNotices() {
	if m.hasOpenOverlap() {
		m.notices = append(m.notices, m.overlapNotice())
	}
	if blockers := m.openBlockers(); len(blockers) > 0 {
		m.notices = append(m.notices, m.reviewNotice(blockers))
	}
	if m.delivery.state == deliveryCIRed {
		m.notices = append(m.notices, m.checkNotice())
	}
}

func (m *panelModel) overlapNotice() notice {
	n := notice{
		tab: integrationTab, link: "View integration", status: running, kind: "File overlap",
		title:   "Combining overlapping changes",
		summary: "The conductor is resolving changes that touch the same files.",
	}
	var parts, files []string
	for _, row := range m.source.Run.Overlaps {
		if row.State != overlapOpen {
			continue
		}
		if !slices.Contains(files, row.Path) {
			files = append(files, row.Path)
		}
		if title := m.partTitle(row.Part); !slices.Contains(parts, title) {
			parts = append(parts, title)
		}
		n.details = append(n.details, fact(row.Part, fmt.Sprintf("%s (lines %d to %d)", row.Path, row.First, row.Last)))
	}
	for _, file := range m.source.Git.Conflicts {
		if !slices.Contains(files, file) {
			files = append(files, file)
			n.details = append(n.details, fact("File", file))
		}
	}
	if len(files) > 0 {
		n.title = "Overlapping edits in " + filepath.Base(files[0])
		if len(files) > 1 {
			n.title = fmt.Sprintf("Overlapping edits in %d files", len(files))
		}
	}
	if len(parts) > 1 {
		n.summary = strings.Join(parts, " and ") + " changed the same lines. The conductor is combining both changes."
	}
	for _, part := range m.parts {
		if part.run.State == integrating && part.landed == nil {
			n.live = "Conductor combining " + part.Title
			break
		}
	}
	if latest, ok := m.latestRepair("combine"); ok {
		n.since = latest.At
	}
	return n
}

func (m *panelModel) openBlockers() []contracts.PanelFinding {
	var blockers []contracts.PanelFinding
	for _, item := range m.source.Findings {
		if isOpenBlocker(item.value) {
			blockers = append(blockers, item.value)
		}
	}
	return blockers
}

func (m *panelModel) reviewNotice(blockers []contracts.PanelFinding) notice {
	n := notice{
		tab: reviewTab, link: "View findings", status: running, kind: "Review fix",
		title:   fmt.Sprintf("%d must-fix issues found", len(blockers)),
		summary: "The findings need a fix. Review checks again once the fix lands.",
	}
	if len(blockers) == 1 {
		n.title = blockers[0].Title
		n.summary = "This finding needs a fix. Review checks again once the fix lands."
	}
	if latest, ok := m.latestRepair(reviewTab); ok {
		n.since, n.live = latest.At, m.repairLine(latest.Part, "")
		n.summary = "The conductor sent work back for a fix. Review checks again once the fix lands."
	}
	if !slices.ContainsFunc(blockers, func(f contracts.PanelFinding) bool { return f.Disposition != findingSentBack }) {
		n.summary = "The conductor sent them back for a fix. Review checks again once the fix lands."
		if len(blockers) == 1 {
			n.summary = "The conductor sent it back for a fix. Review checks again once the fix lands."
		}
	}
	for _, finding := range blockers[:min(len(blockers), 6)] {
		if finding.Location != "" {
			n.details = append(n.details, fact(finding.Title, finding.Location))
		}
	}
	return n
}

func (m *panelModel) checkNotice() notice {
	n := notice{
		tab: deliveryTab, link: "View checks", status: failed, kind: "Automated check",
		title: "A check failed", summary: "The conductor is handling the failed check.",
	}
	var names []string
	for _, check := range m.delivery.checks {
		if check.Status == failed {
			names = append(names, check.Label)
			if check.Detail != "" {
				n.details = append(n.details, fact(check.Label, check.Detail))
			}
		}
	}
	if len(names) == 1 {
		n.title = names[0] + " failed"
	} else if len(names) > 1 {
		n.title = fmt.Sprintf("%d checks failed", len(names))
	}
	if latest, ok := m.latestRepair(shipStage); ok {
		n.since, n.summary = latest.At, latest.Reason
		n.title += " in " + m.partTitle(latest.Part)
		n.live = m.repairLine(latest.Part, " · checks run again once it lands")
	}
	return n
}

// noticeFor returns the card of the tab's own notice, without the link to itself.
func (m *panelModel) noticeFor(tab string) []contracts.PanelBlock {
	var blocks []contracts.PanelBlock
	for _, n := range m.notices {
		if n.tab == tab {
			blocks = append(blocks, n.card(false))
		}
	}
	return blocks
}

func (m *panelModel) technicalDetails() contracts.PanelBlock {
	source := m.source
	var blocks []contracts.PanelBlock
	var hint []string
	for _, item := range []struct{ label, hint, value string }{
		{"Branch", "Branch", source.Run.Branch},
		{"Latest commit", "commit", source.Git.Head},
		{"Pull request", "pull request", prLabel(source.Run.PR)},
		{"Plan folder", "plan folder", source.Attachment.SpecDir},
	} {
		if item.value != "" {
			blocks = append(blocks, fact(item.label, item.value))
			hint = append(hint, item.hint)
		}
	}
	if len(source.Partial) > 0 {
		items := slices.Clone(source.Partial)
		slices.Sort(items)
		blocks = append(blocks, textBlock("Unavailable · "+strings.Join(slices.Compact(items), ", ")))
		hint = append(hint, "unavailable data")
	}
	if len(blocks) == 0 {
		return contracts.PanelBlock{}
	}
	section := details(blocks...)
	if len(hint) > 0 {
		hint[0] = strings.ToUpper(hint[0][:1]) + hint[0][1:]
	}
	section.Subtitle = strings.Join(hint, " · ")
	return section
}

func prLabel(number int) string {
	if number < 1 {
		return ""
	}
	return fmt.Sprintf("#%d", number)
}
