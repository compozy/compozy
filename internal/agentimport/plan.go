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

func preview(e *entry, now time.Time) AgentImportItem {
	item := AgentImportItem{Kind: e.kind, ID: fingerprint(e.kind, e.key), Reason: cmp.Or(e.reason, "included")}
	item.Title, item.SecretLines = clean(e.title)
	if item.Title == "" || len(item.Title) > 160 || strings.ContainsAny(item.Title, "\n\x1b") {
		item.Title = e.kind
	}
	text, count := clean(e.body)
	item.SecretLines += count + e.omitted
	if e.kind == "note" {
		text = rulePrefix.ReplaceAllString(text, "")
		text = strings.Join(strings.Fields(text), " ")
		if text != "" {
			note, err := agentmemory.FormatEntry(cmp.Or(e.date, now), "general", text, "")
			if err != nil {
				item.Reason = "too_large"
			} else {
				text = note
			}
		}
	}
	if item.SecretLines > 0 && text == "" {
		item.Reason = "secret"
	}
	if e.kind == "skill" && len(text) > 1<<20 || e.kind == "heartbeat" && len(text) > 32768 {
		item.Reason = "too_large"
	}
	if !slices.Contains([]string{"included", "suspicious", "schedule_changed"}, item.Reason) {
		return item
	}
	if text == "" {
		item.Reason = "unsupported"
		return item
	}
	item.Text = text
	item.Schedule = e.schedule
	scan(&item)
	if item.Kind == "skill" && item.Reason != "critical" {
		if !skillDocument(&item) {
			item.Reason = "unsupported"
			item.Text = ""
			return item
		}
		scan(&item)
	}
	item.Selectable = item.Reason != "critical"
	item.Selected = item.Selectable && item.Reason == "included"
	item.Entered = item.Selected
	return item
}

// Author only inert metadata. Never install producer hooks, permissions or
// MCP server declarations, even when a person selects a flagged skill.
func skillDocument(item *AgentImportItem) bool {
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

func scan(item *AgentImportItem) {
	if item.Kind == "skill" {
		for _, warning := range skills.VerifyContent(item.Text) {
			if warning.Severity == skills.SeverityCritical {
				item.Reason, item.Rule = "critical", warning.Pattern
				return
			}
			item.Reason, item.Rule = "suspicious", warning.Pattern
		}
		if strings.Contains(item.Text, "hooks:") || strings.Contains(item.Text, "mcpServers:") ||
			strings.Contains(item.Text, "mcp_servers:") {
			item.Reason = "suspicious"
		}
	}
	if rules := contentscan.ScanExternal(item.Title + "\n" + item.Text); len(rules) > 0 {
		item.Reason, item.Rule = "suspicious", rules[0]
	}
}

// Plan never reads the filesystem or the clock. Apply repeats this projection
// using the same date and checks the result before it accepts any selection.
func Plan(b Bundle, target Target) ImportPlan {
	plan := ImportPlan{
		Source:    b.Source,
		Agent:     target.Name,
		Items:     []AgentImportItem{},
		ExpiresAt: target.Date.Add(30 * time.Minute),
	}
	entries := make([]entry, 0, len(b.entries))
	for i := range b.entries {
		if b.entries[i].kind != "note" {
			entries = append(entries, b.entries[i])
		}
	}
	firstNote := len(entries)
	// Append-only text stores put the newest undated item last.
	for i := len(b.entries) - 1; i >= 0; i-- {
		if b.entries[i].kind == "note" {
			entries = append(entries, b.entries[i])
		}
	}
	slices.SortStableFunc(entries[firstNote:], func(a, b entry) int { return b.date.Compare(a.date) })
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
		if item.Kind == "heartbeat" && target.Heartbeat ||
			item.Kind == "skill" && target.Skills[strings.ToLower(item.Title)] {
			item.Selectable, item.Selected, item.Entered, item.Reason = false, false, false, "existing"
		}
		if item.Kind == "note" && item.Selected {
			if next, ok := appendNote(memory, item.Text); ok {
				memory = next
			} else {
				item.Selected, item.Entered, item.Reason = false, false, "memory_limit"
			}
		}
		plan.SecretLines += item.SecretLines
		plan.Items = append(plan.Items, item)
	}
	if len(target.Imported) == 0 {
		for _, code := range []string{"permissions", "channels", "credentials", "history", "settings"} {
			plan.Items = append(
				plan.Items,
				AgentImportItem{ID: fingerprint("excluded", code), Title: code, Kind: "excluded", Reason: code},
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
