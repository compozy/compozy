package transcript

import (
	"bytes"
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/toolmeta"
)

const (
	inlineToolBytes = 4 << 10
	cardTextBytes   = 512
	cardFailure     = "failed"
	cardContent     = "content"
	cardEmpty       = "empty"
)

// ToolCard keeps the short input in the part header, outside the blob encoder.
type ToolCard struct {
	ToolCardDetails
	Input json.RawMessage `json:"input,omitempty"`
}

// BuildToolCard returns nil for calls that must stay complete.
func BuildToolCard(part UIMessagePart) *ToolCard {
	size := len(part.Input) + len(part.RawInput) + len(part.Output) + len(part.Data)
	if size <= inlineToolBytes || part.ToolCallID == "" || part.Preliminary ||
		(part.State != uiToolStateOutput && part.State != uiToolStateError) {
		return nil
	}
	tool, args := toolmeta.UnwrapToolArguments(part.ToolIdentity(), part.Input)
	tool = toolmeta.NormalizeHostedToolName(
		cmp.Or(tool, part.CanonicalToolID, part.ToolName, strings.TrimPrefix(part.Type, "tool-")),
	)
	if tool == sessionPromptToolID || strings.HasPrefix(tool, "compozy__subagent_") || tool == "Agent" ||
		tool == "Task" ||
		part.ToolCategory == string(toolmeta.CategorySubagent) {
		return nil
	}
	input := cardInput(args)
	card := &ToolCard{}
	card.Omitted, card.Bytes = true, size
	images := partImages{}
	images.collect(part)
	for _, img := range images {
		card.Images = append(card.Images, img.ToolImageRef)
	}
	result := readCardOutput(part.Output)
	card.readOutcome(part, result)
	card.Expandable = card.Outcome != cardEmpty || result.raw != nil ||
		cardInputExpandable(tool, input, part.ToolTarget)
	if tool == editToolName || tool == writeToolName {
		card.readFile(tool, input)
	}
	card.readTerminal(result.raw)
	if strings.HasPrefix(tool, "compozy__browser_") {
		card.Page = cardBrowserPage(result.raw, input)
	}
	card.Input, card.InputShortened = shortCardInput(part.Input)
	return card
}

// Apply replaces only the fields that the detail route restores.
func (c *ToolCard) Apply(part *UIMessagePart) {
	if c == nil {
		return
	}
	part.Details = &c.ToolCardDetails
	part.Output, part.RawInput, part.Data = nil, nil, nil
	if len(c.Input) != 0 {
		part.Input = c.Input
	}
	part.ErrorText = truncateUTF8Bytes(part.ErrorText, cardTextBytes)
}

func cardInput(raw json.RawMessage) map[string]any {
	var value map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return nil
	}
	return value
}

func shortCardInput(raw json.RawMessage) (json.RawMessage, []string) {
	if len(raw) <= cardTextBytes {
		return nil, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil {
		return nil, nil
	}
	var shortened []string
	if args, ok := value.(map[string]any); ok {
		for field, arg := range args {
			next, changed := shortCardText(arg)
			if changed {
				shortened = append(shortened, field)
				args[field] = next
			}
		}
		slices.Sort(shortened)
	} else if next, changed := shortCardText(value); changed {
		value = next
		shortened = []string{"$"}
	}
	if len(shortened) == 0 {
		return nil, nil
	}
	return rawMessageFromValue(value), shortened
}

func shortCardText(value any) (any, bool) {
	changed := false
	switch typed := value.(type) {
	case string:
		if len(typed) > cardTextBytes {
			return truncateUTF8Bytes(typed, cardTextBytes-len("…")) + "…", true
		}
	case map[string]any:
		for key, child := range typed {
			next, cut := shortCardText(child)
			typed[key] = next
			changed = changed || cut
		}
	case []any:
		for i, child := range typed {
			next, cut := shortCardText(child)
			typed[i] = next
			changed = changed || cut
		}
	}
	return value, changed
}

func cardInputExpandable(tool string, input map[string]any, target string) bool {
	if tool == "Read" {
		for key, value := range input {
			switch key {
			case "file_path", "filePath", "path", "Path", "AbsolutePath":
				continue
			}
			if value != nil && value != "" {
				return true
			}
		}
		return false
	}
	if len(input) > 0 {
		return true
	}
	switch tool {
	case "Bash", writeToolName, editToolName, "Grep", "Glob", "TodoWrite":
		return target != ""
	}
	return false
}

// Only the error channel can turn an otherwise successful call into a failure.
var cardStderrFailure = regexp.MustCompile(
	`(?i:command not found|no such file or directory|exit(?:ed)? with (?:exit )?code\s+[1-9]\d*|exit status\s+[1-9]\d*)|\bENOENT\b`,
)

type cardOutput struct {
	raw       map[string]any
	text, err string
}

func readCardOutput(output json.RawMessage) cardOutput {
	var value any
	if len(output) == 0 || json.Unmarshal(output, &value) != nil || value == nil {
		return cardOutput{}
	}
	if obj, ok := value.(map[string]any); ok {
		if _, event := obj["type"].(string); event {
			result := cardOutput{err: nestedString(obj, "error")}
			if raw, found := obj["raw"].(map[string]any); found {
				result.raw = raw
			} else {
				result.text = nestedString(obj, "text")
			}
			return result
		}
		return cardOutput{raw: obj}
	}
	if text, ok := value.(string); ok {
		return cardOutput{text: text}
	}
	return cardOutput{text: string(output)}
}

func (c *ToolCard) readOutcome(part UIMessagePart, result cardOutput) {
	raw := result.raw
	failure, ok := raw["error"].(string)
	if !ok {
		failure = result.err
	}
	stderr := nestedString(raw, "stderr")
	switch {
	case part.State == uiToolStateError || strings.TrimSpace(failure) != "" || cardStderrFailure.MatchString(stderr):
		c.Outcome = cardFailure
		c.Error = truncateUTF8Bytes(firstNonEmpty(part.ErrorText, failure, stderr), cardTextBytes)
	case len(c.Images) > 0 || firstNonEmpty(
		result.text,
		stderr,
		nestedString(raw, "stdout"),
		nestedString(raw, "filePath"),
		nestedString(
			raw,
			"file_path",
		),
		nestedString(raw, "content"),
	) != "" || cardHasPatch(raw) || cardHasEnvelope(raw):
		c.Outcome = cardContent
	default:
		c.Outcome = cardEmpty
	}
}

func cardHasPatch(raw map[string]any) bool {
	for _, key := range []string{"structuredPatch", "structured_patch"} {
		if patch, ok := raw[key].([]any); ok {
			return len(patch) > 0
		}
	}
	return false
}

func cardHasEnvelope(raw map[string]any) bool {
	for _, value := range []any{raw, raw["rawOutput"], raw["raw_output"]} {
		row, ok := value.(map[string]any)
		if !ok {
			continue
		}
		if nestedBool(row, "truncated") || cardHasArtifacts(row["artifacts"]) ||
			firstNonEmpty(nestedString(row, "preview"), extractLegacyContentText(row["content"])) != "" {
			return true
		}
		if meta, found := row["_meta"].(map[string]any); found && cardHasArtifacts(meta["compozy/artifacts"]) {
			return true
		}
	}
	return false
}

func cardHasArtifacts(value any) bool {
	refs, ok := value.([]any)
	if !ok {
		return false
	}
	for _, ref := range refs {
		artifact, found := ref.(map[string]any)
		if !found {
			continue
		}
		if _, hasURI := artifact["uri"].(string); hasURI {
			return true
		}
	}
	return false
}

func (c *ToolCard) readTerminal(raw map[string]any) {
	record := raw
	for _, value := range []any{raw["structured"], raw["raw_output"], raw["rawOutput"]} {
		next, ok := value.(map[string]any)
		if text, isText := value.(string); isText && strings.HasPrefix(strings.TrimSpace(text), "{") {
			ok = json.Unmarshal([]byte(text), &next) == nil
		}
		if ok {
			record = next
			break
		}
	}
	c.TerminalID = firstNonEmpty(nestedString(record, "terminal_id"))
	if exit, ok := record["exit_code"].(float64); ok && float64(int(exit)) == exit {
		code := int(exit)
		c.ExitCode = &code
	}
	if duration, ok := record["duration_ms"].(float64); ok && duration > 0 {
		c.DurationMS = &duration
	}
	if running, ok := record["still_running"].(bool); ok {
		c.StillRunning = &running
	}
	switch signal := nestedString(record, "signal"); signal {
	case "INT", "HUP", "KILL", "TERM":
		c.Signal = signal
	}
}

func cardBrowserPage(raw, input map[string]any) *ToolCardPage {
	page, ok := acp.BrowserResultPage(raw, input)
	if !ok {
		return nil
	}
	return &ToolCardPage{
		TabID: page.TabID, URL: page.URL, Title: page.Title, ArtifactID: page.ArtifactID,
		Ephemeral: page.Ephemeral != nil && *page.Ephemeral, BrowserProfile: page.BrowserProfile,
	}
}
