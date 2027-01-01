package agentimport

import (
	"cmp"
	"encoding/json/v2"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/contentscan"
	"github.com/compozy/compozy/internal/frontmatter"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/skills"
	yaml "gopkg.in/yaml.v3"
)

var rulePrefix = regexp.MustCompile(`(?i)^\s*(?:[-*]\s*)?(?:\[rule\]\s*)+`)

var assignment = regexp.MustCompile(
	`(?i)\b(?:password|passwd|passphrase|secret|token|api[_-]?key|private[_-]?key|authorization)\s*[:=]\s*\S+`,
)

// A redaction is a deletion of the entire original line. A multiline
// credential must never leave its body behind.
func clean(raw string) (string, int) {
	var out []string
	dropped := 0
	private := false
	for line := range strings.SplitSeq(strings.ReplaceAll(raw, "\r", "\n"), "\n") {
		masked := redact.String(line)
		if strings.Contains(line, "-----BEGIN ") && strings.Contains(line, "PRIVATE KEY-----") {
			private = true
		}
		if private || masked != line || strings.Contains(masked, redact.Marker) || assignment.MatchString(line) {
			dropped++
			if strings.Contains(line, "-----END ") {
				private = false
			}
			continue
		}
		out = append(out, line)
	}
	text := strings.TrimSpace(strings.Join(out, "\n"))
	if redact.String(text) != text {
		return "", dropped + len(out)
	}
	return text, dropped
}

func preview(e *entry, now time.Time) PreviewItem {
	item := PreviewItem{Kind: e.kind, ID: fingerprint(e.kind, e.key), Reason: cmp.Or(e.reason, ReasonIncluded)}
	item.Title, item.SecretLines = clean(e.title)
	if item.Title == "" || len(item.Title) > 160 || strings.ContainsAny(item.Title, "\n\x1b") {
		item.Title = e.kind
	}
	text, count := clean(e.body)
	item.SecretLines += count + e.omitted
	if e.kind == KindNote {
		text = item.formatNote(text, cmp.Or(e.date, now))
	}
	if item.SecretLines > 0 && text == "" {
		item.Reason = ReasonSecret
	}
	if e.kind == KindSkill && len(text) > 1<<20 || e.kind == KindHeartbeat && len(text) > 32768 {
		item.Reason = ReasonTooLarge
	}
	if !slices.Contains([]string{ReasonIncluded, ReasonSuspicious, ReasonScheduleChanged}, item.Reason) {
		return item
	}
	if text == "" {
		item.Reason = ReasonUnsupported
		return item
	}
	item.Text = text
	item.Schedule = e.schedule
	scan(&item)
	if item.Kind == KindSkill && item.Reason != ReasonCritical {
		if !skillDocument(&item) {
			item.Reason = ReasonUnsupported
			item.Text = ""
			return item
		}
		scan(&item)
	}
	item.Selectable = item.Reason != ReasonCritical
	item.Selected = item.Selectable && item.Reason == ReasonIncluded
	item.Entered = item.Selected
	return item
}

// Author only inert metadata. Never install producer hooks, permissions or
// MCP server declarations, even when a person selects a flagged skill.
func skillDocument(item *PreviewItem) bool {
	body := item.Text
	meta := struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}{Name: item.Title, Description: item.Title}
	if strings.HasPrefix(body, "---\n") {
		parts, err := frontmatter.Split([]byte(body))
		if err != nil || yaml.Unmarshal(parts.Metadata, &meta) != nil {
			return false
		}
		body = parts.Body
	}
	meta.Name = item.Title
	if strings.TrimSpace(meta.Description) == "" {
		meta.Description = item.Title
	}
	data, err := yaml.Marshal(meta)
	if err != nil {
		return false
	}
	item.Text = "---\n" + string(data) + "---\n" + strings.TrimSpace(body)
	return len(item.Text) <= 1<<20 && redact.String(item.Text) == item.Text
}

func scan(item *PreviewItem) {
	if item.Kind == KindSkill {
		for _, warning := range skills.VerifyContent(item.Text) {
			if warning.Severity == skills.SeverityCritical {
				item.Reason, item.Rule = ReasonCritical, warning.Pattern
				return
			}
			item.Reason, item.Rule = ReasonSuspicious, warning.Pattern
		}
		if strings.Contains(item.Text, "hooks:") || strings.Contains(item.Text, "mcpServers:") ||
			strings.Contains(item.Text, "mcp_servers:") {
			item.Reason = ReasonSuspicious
		}
	}
	if rules := contentscan.ScanExternal(item.Title + "\n" + item.Text); len(rules) > 0 {
		item.Reason, item.Rule = ReasonSuspicious, rules[0]
	}
}

// Plan never reads the filesystem or the clock. Apply repeats this projection
// using the same date and checks the result before it accepts any selection.
func Plan(b Bundle, target Target) ImportPlan {
	plan := ImportPlan{
		Source:    b.Source,
		Agent:     target.Name,
		Items:     []PreviewItem{},
		ExpiresAt: target.Date.Add(30 * time.Minute),
	}
	entries := b.orderedEntries()
	memory := target.Memory
	seen := map[string]bool{}
	for i := range entries {
		item := preview(&entries[i], target.Date)
		if seen[item.ID] || target.Imported[item.ID] != "" {
			continue
		}
		seen[item.ID] = true
		if target.Imported != nil && !item.Selectable {
			continue
		}
		if item.Kind == KindHeartbeat && target.Heartbeat ||
			item.Kind == KindSkill && target.Skills[strings.ToLower(item.Title)] {
			item.Selectable, item.Selected, item.Entered, item.Reason = false, false, false, ReasonExisting
		}
		if item.Kind == KindNote && item.Selected {
			if next, ok := appendNote(memory, item.Text); ok {
				memory = next
			} else {
				item.Selected, item.Entered, item.Reason = false, false, ReasonMemoryLimit
			}
		}
		plan.SecretLines += item.SecretLines
		plan.Items = append(plan.Items, item)
	}
	if len(target.Imported) == 0 {
		for _, code := range []string{ReasonPermissions, ReasonChannels, ReasonCredentials, ReasonHistory, ReasonSettings} {
			plan.Items = append(
				plan.Items,
				PreviewItem{ID: fingerprint(KindExcluded, code), Title: code, Kind: KindExcluded, Reason: code},
			)
		}
	}
	data, err := json.Marshal(plan, json.Deterministic(true))
	if err != nil {
		return ImportPlan{}
	}
	plan.Digest = fingerprint(b.digest, target.Memory, string(data))
	return plan
}

func appendNote(old, note string) (string, bool) {
	if old != "" && !strings.HasSuffix(old, "\n") {
		old += "\n"
	}
	next := old + note + "\n"
	budget := agentmemory.Measure(next)
	return next, budget.Lines <= budget.MaxLines && budget.Bytes <= budget.MaxBytes
}

func (item *PreviewItem) formatNote(text string, date time.Time) string {
	text = rulePrefix.ReplaceAllString(text, "")
	text = strings.Join(strings.Fields(text), " ")
	if text != "" {
		note, err := agentmemory.FormatEntry(date, "general", text, "")
		if err != nil {
			item.Reason = ReasonTooLarge
		} else {
			text = note
		}
	}
	return text
}

func (b *Bundle) orderedEntries() []entry {
	entries := make([]entry, 0, len(b.entries))
	for i := range b.entries {
		if b.entries[i].kind != KindNote {
			entries = append(entries, b.entries[i])
		}
	}
	firstNote := len(entries)
	// Append-only text stores put the newest undated item last.
	for i := len(b.entries) - 1; i >= 0; i-- {
		if b.entries[i].kind == KindNote {
			entries = append(entries, b.entries[i])
		}
	}
	slices.SortStableFunc(entries[firstNote:], func(a, b entry) int { return b.date.Compare(a.date) })
	return entries
}

func noteDate(layout, value string) time.Time {
	when, err := time.Parse(layout, value)
	if err != nil {
		return time.Time{}
	}
	return when
}
