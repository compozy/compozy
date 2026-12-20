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

// notice is one "Handled by conductor" card: work the conductor does without the operator.
type notice struct {
	tab, link, status    string
	kind, title, summary string
	live                 string
	since                time.Time
	details              []contracts.PanelBlock
}

// card renders the notice as a toned section. The Overview copy links to the owning tab.
func (n notice) card(withLink bool, locale panelLanguage) contracts.PanelBlock {
	blocks := []contracts.PanelBlock{textBlock(n.summary)}
	if n.live != "" {
		blocks = append(blocks, panel.Banner(contracts.PanelBlock{Status: running, Text: n.live}))
	}
	if len(n.details) > 0 {
		blocks = append(blocks, locale.details(n.details...))
	}
	if withLink {
		blocks = append(blocks, tabLink(n.tab, n.link))
	}
	return panel.Section(contracts.PanelBlock{
		Title:    locale.text("spec_cycle_conductor_notice_title"),
		Hint:     locale.text("spec_cycle_conductor_notice_help"),
		Tone:     neutralTone,
		Status:   n.status,
		Label:    n.kind,
		Subtitle: n.title,
		Spans:    timeSpans(n.since),
		Blocks:   blocks,
	})
}

// needsInput renders one of the three operator stops as an attention card.
func (locale panelLanguage) needsInput(
	kind, title, reason string,
	extras ...contracts.PanelBlock,
) contracts.PanelBlock {
	var content []contracts.PanelBlock
	if reason != "" {
		content = append(content, textBlock(reason))
	}
	for i := range extras {
		if extras[i].Type != "" {
			content = append(content, extras[i])
		}
	}
	content = append(content, textBlock(locale.text("spec_cycle_reply_in_chat")))
	return panel.Section(contracts.PanelBlock{
		Title: locale.text(
			"spec_cycle_needs_input_title",
		),
		Hint:     locale.text("spec_cycle_needs_input_help"),
		Tone:     attention,
		Status:   attention,
		Label:    kind,
		Subtitle: title,
		Blocks:   content,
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
	return m.locale.format("spec_cycle_builder_repairing", map[string]any{paramPart: m.partTitle(part)}) + suffix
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
		tab:     integrationTab,
		link:    m.locale.text("spec_cycle_view_integration"),
		status:  running,
		kind:    m.locale.text("spec_cycle_file_overlap"),
		title:   m.locale.text("spec_cycle_combining_overlaps"),
		summary: m.locale.text("spec_cycle_resolving_overlaps"),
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
		n.details = append(
			n.details,
			fact(
				row.Part,
				m.locale.format(
					"spec_cycle_file_lines",
					map[string]any{"path": row.Path, "first": row.First, "last": row.Last},
				),
			),
		)
	}
	for _, file := range m.source.Git.Conflicts {
		if !slices.Contains(files, file) {
			files = append(files, file)
			n.details = append(n.details, fact(m.locale.text("spec_cycle_file"), file))
		}
	}
	if len(files) > 0 {
		n.title = m.locale.format("spec_cycle_overlapping_file", map[string]any{"file": filepath.Base(files[0])})
		if len(files) > 1 {
			n.title = m.locale.format("spec_cycle_overlapping_files_count", map[string]any{paramCount: len(files)})
		}
	}
	if len(parts) > 1 {
		n.summary = m.locale.format(
			"spec_cycle_same_lines",
			map[string]any{"parts": strings.Join(parts, m.locale.text("spec_cycle_conjunction"))},
		)
	}
	for _, part := range m.parts {
		if part.run.State == integrating && part.landed == nil {
			n.live = m.locale.format("spec_cycle_conductor_combining", map[string]any{paramPart: part.Title})
			break
		}
	}
	if latest, ok := m.latestRepair(combineStage); ok {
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
		tab:    reviewTab,
		link:   m.locale.text("spec_cycle_view_findings"),
		status: running,
		kind:   m.locale.text("spec_cycle_review_fix"),
		title: m.locale.format(
			m.locale.plural("spec_cycle_blockers_found", len(blockers)),
			map[string]any{paramCount: len(blockers)},
		),
		summary: m.locale.text("spec_cycle_findings_need_fix"),
	}
	if len(blockers) == 1 {
		n.title = blockers[0].Title
		n.summary = m.locale.text("spec_cycle_finding_needs_fix")
	}
	if latest, ok := m.latestRepair(reviewTab); ok {
		n.since, n.live = latest.At, m.repairLine(latest.Part, "")
		n.summary = m.locale.text("spec_cycle_work_sent_back")
	}
	if !slices.ContainsFunc(blockers, func(f contracts.PanelFinding) bool { return f.Disposition != findingSentBack }) {
		n.summary = m.locale.text("spec_cycle_findings_sent_back")
		if len(blockers) == 1 {
			n.summary = m.locale.text("spec_cycle_finding_sent_back_notice")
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
		tab:     deliveryTab,
		link:    m.locale.text("spec_cycle_view_checks"),
		status:  failed,
		kind:    m.locale.text("spec_cycle_automated_check"),
		title:   m.locale.text("spec_cycle_check_failure"),
		summary: m.locale.text("spec_cycle_handling_check"),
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
		n.title = m.locale.format("spec_cycle_check_failure_title", map[string]any{"name": names[0]})
	} else if len(names) > 1 {
		n.title = m.locale.format("spec_cycle_checks_failed", map[string]any{paramCount: len(names)})
	}
	if latest, ok := m.latestRepair(shipStage); ok {
		n.since, n.summary = latest.At, latest.Reason
		n.title += m.locale.format("spec_cycle_in_part", map[string]any{paramPart: m.partTitle(latest.Part)})
		n.live = m.repairLine(latest.Part, m.locale.text("spec_cycle_rerun_checks"))
	}
	return n
}

// noticeFor returns the card of the tab's own notice, without the link to itself.
func (m *panelModel) noticeFor(tab string) []contracts.PanelBlock {
	var blocks []contracts.PanelBlock
	for _, n := range m.notices {
		if n.tab == tab {
			blocks = append(blocks, n.card(false, m.locale))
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
		{m.locale.text("spec_cycle_latest_commit"), "commit", source.Git.Head},
		{"Pull request", "pull request", prLabel(source.Run.PR)},
		{m.locale.text("spec_cycle_plan_folder"), m.locale.text("spec_cycle_plan_folder_hint"), source.Attachment.SpecDir},
	} {
		if item.value != "" {
			blocks = append(blocks, fact(item.label, item.value))
			hint = append(hint, item.hint)
		}
	}
	if len(source.Partial) > 0 {
		items := slices.Clone(source.Partial)
		for i, item := range items {
			items[i] = m.locale.partialLabel(item)
		}
		slices.Sort(items)
		blocks = append(
			blocks,
			textBlock(
				m.locale.format(
					"spec_cycle_unavailable",
					map[string]any{"items": strings.Join(slices.Compact(items), ", ")},
				),
			),
		)
		hint = append(hint, m.locale.text("spec_cycle_unavailable_data"))
	}
	if len(blocks) == 0 {
		return contracts.PanelBlock{}
	}
	section := m.locale.details(blocks...)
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
