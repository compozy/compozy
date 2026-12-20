package toolmeta

import (
	"cmp"
	"encoding/base32"
	"encoding/json"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/redact"
)

type ToolCategory string

const (
	CategoryExecute  ToolCategory = "execute"
	CategoryRead     ToolCategory = "read"
	CategoryWrite    ToolCategory = "write"
	CategoryEdit     ToolCategory = "edit"
	CategoryDelete   ToolCategory = "delete"
	CategoryMove     ToolCategory = "move"
	CategorySearch   ToolCategory = "search"
	CategoryFetch    ToolCategory = "fetch"
	CategoryMCP      ToolCategory = "mcp"
	CategorySubagent ToolCategory = "subagent"
	CategoryTask     ToolCategory = "task"
	CategoryThink    ToolCategory = "think"
	CategoryOther    ToolCategory = "other"
)

type ToolVisibility string

const (
	VisibilityVisible  ToolVisibility = "visible"
	VisibilityInternal ToolVisibility = "internal"
)

type ToolOutcome string

const (
	OutcomeCompleted ToolOutcome = "completed"
	OutcomeFailed    ToolOutcome = "failed"
	OutcomeDeclined  ToolOutcome = "declined"
	OutcomeTimedOut  ToolOutcome = "timed_out"
	OutcomeCanceled  ToolOutcome = "canceled"
)

type PresentationSource string

const (
	PresentationSourceCurated    PresentationSource = "curated"
	PresentationSourceDescriptor PresentationSource = "descriptor"
)

// ToolPresentationSnapshot is an immutable, redacted snapshot persisted at ingestion.
type ToolPresentationSnapshot struct {
	Source  PresentationSource `json:"source"`
	Label   string             `json:"label,omitempty"`   // verbatim descriptor friendly_verb ONLY
	Preview string             `json:"preview,omitempty"` // redacted declarative preview from toolmeta.Render
}

// ToolIdentity captures pure, retained-field canonical identity, persisted strength rank, and lifecycle state.
type ToolIdentity struct {
	CanonicalToolID string         `json:"canonical_tool_id,omitempty"` // builtin name or registry ID (compozy__/ext__/mcp__)
	Category        ToolCategory   `json:"tool_category,omitempty"`
	ToolKind        string         `json:"tool_kind,omitempty"`
	MCPServer       string         `json:"mcp_server,omitempty"`
	MCPTool         string         `json:"mcp_tool,omitempty"`
	Target          string         `json:"tool_target,omitempty"`
	Visibility      ToolVisibility `json:"tool_visibility,omitempty"`
	Outcome         ToolOutcome    `json:"tool_outcome,omitempty"`
	Strength        uint8          `json:"tool_identity_strength,omitempty"` // 0..4 monotonic identity merge rank
}

// IdentityInput contains retained provider facts. Only ingestion knows the session roots.
type IdentityInput struct {
	ToolName, ProviderToolName, ToolKind, Title         string
	MCPServer, WorkspaceRoot, WorktreeRoot, CompozyHome string
	RawInput, RawResult                                 json.RawMessage
	ToolError, KnownWorkspaceRoot, IsResult             bool
}

const registryPart = `[a-z][a-z0-9]*(_[a-z0-9]+)*`

var (
	registrySegment = regexp.MustCompile("^" + registryPart + "$")
	registryName    = regexp.MustCompile("^(compozy(__" + registryPart + ")+" +
		"|ext(__" + registryPart + "){2,}" +
		"|mcp__" + registryPart + "__(" + registryPart + "|raw__x[a-z2-7]+))$")
	simplePair         = regexp.MustCompile("^([a-zA-Z][a-zA-Z0-9_-]*)[:/]([a-zA-Z][a-zA-Z0-9_-]*)$")
	rawEncoding        = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)
	segmentPunctuation = strings.NewReplacer("-", "_", ".", "_")
)

func validRegistryID(id string) bool {
	return len(id) <= 64 && registryName.MatchString(id)
}

// ResolveRegistryToolID mirrors tools.Canonicalize. The registry imports toolmeta.
func ResolveRegistryToolID(id ToolIdentity) string {
	if validRegistryID(id.CanonicalToolID) {
		return id.CanonicalToolID
	}
	if id.MCPServer == HostedServerName && validRegistryID(id.MCPTool) {
		return id.MCPTool
	}
	segment := func(s string) string {
		if len(s) != utf8.RuneCountInString(s) {
			return ""
		}
		return segmentPunctuation.Replace(strings.ToLower(strings.Trim(s, " \t\n\r\v\f")))
	}
	server, tool := segment(id.MCPServer), segment(id.MCPTool)
	if !registrySegment.MatchString(server) || strings.TrimSpace(id.MCPTool) == "" ||
		strings.ContainsRune(id.MCPTool, 0) || !utf8.ValidString(id.MCPTool) {
		return ""
	}
	prefix := "mcp__" + server + "__"
	if registrySegment.MatchString(tool) && len(prefix)+len(tool) <= 64 {
		return prefix + tool
	}
	prefix += "raw__x"
	if len(prefix)+rawEncoding.EncodedLen(len(id.MCPTool)) > 64 {
		return ""
	}
	return prefix + rawEncoding.EncodeToString([]byte(id.MCPTool))
}

func registryIdentity(name string) (ToolIdentity, bool) {
	id := ToolIdentity{Category: CategoryMCP, Strength: 4}
	normalized := NormalizeHostedToolName(name)
	if normalized != name && validRegistryID(normalized) {
		id.MCPServer, id.MCPTool, id.CanonicalToolID = HostedServerName, normalized, normalized
		return id, true
	}
	if !validRegistryID(name) {
		return ToolIdentity{}, false
	}
	id.CanonicalToolID = name
	if strings.HasPrefix(name, "compozy__") {
		id.MCPServer, id.MCPTool = HostedServerName, name
	} else {
		parts := strings.SplitN(name, "__", 3)
		id.MCPServer, id.MCPTool = parts[1], parts[2]
	}
	return id, true
}

// ParsePresentationTitle supplies display hints only. Hooks and permissions must use trusted facts.
func ParsePresentationTitle(title string) (ToolIdentity, bool) {
	title = strings.TrimSuffix(strings.TrimSpace(title), "?")
	rank := uint8(2)
	if rest, ok := strings.CutPrefix(title, "MCP Tool "); ok {
		title, rank = rest, 1
	}
	title = strings.TrimPrefix(strings.TrimPrefix(title, "Running "), "Run ")
	if id, ok := registryIdentity(title); ok {
		id.Strength = rank
		return id, true
	}
	if pair := simplePair.FindStringSubmatch(title); pair != nil {
		id := ToolIdentity{Category: CategoryMCP, MCPServer: pair[1], MCPTool: pair[2], Strength: rank}
		id.CanonicalToolID = ResolveRegistryToolID(id)
		return id, id.CanonicalToolID != ""
	}
	return ToolIdentity{}, false
}

func textArg(args map[string]any, keys ...string) string {
	for _, key := range keys {
		if s, ok := args[key].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func mcpIdentity(in IdentityInput, args map[string]any) (ToolIdentity, bool) {
	server, tool := in.MCPServer, strings.TrimSpace(in.ProviderToolName)
	if server != "" {
		tool = strings.TrimPrefix(cmp.Or(tool, in.ToolName), "mcp__"+server+"__")
	} else {
		server, tool = textArg(args, "ServerName"), textArg(args, "ToolName")
		if server == "" || tool == "" {
			server, tool = textArg(args, "server"), textArg(args, "tool")
		}
	}
	if server != "" && tool != "" {
		id := ToolIdentity{Category: CategoryMCP, MCPServer: server, MCPTool: tool, Strength: 4}
		id.CanonicalToolID = ResolveRegistryToolID(id)
		return id, true
	}
	for _, name := range []string{in.ProviderToolName, in.ToolName} {
		if id, ok := registryIdentity(name); ok && !strings.Contains(name, " ") {
			return id, true
		}
	}
	for _, title := range []string{in.ProviderToolName, in.ToolName, in.Title} {
		if in.ToolKind != "" && in.ToolKind != "mcp" && strings.ContainsAny(title, "/:") {
			continue
		}
		if id, ok := ParsePresentationTitle(title); ok {
			return id, true
		}
	}
	return ToolIdentity{}, false
}

// UnwrapToolArguments preserves the wire value if either wrapper is incomplete or inconsistent.
func UnwrapToolArguments(id ToolIdentity, rawInput json.RawMessage) (string, json.RawMessage) {
	registryID := ResolveRegistryToolID(id)
	var obj map[string]json.RawMessage
	if registryID == "" || json.Unmarshal(rawInput, &obj) != nil {
		return registryID, rawInput
	}
	var server, tool string
	keys := [3]string{"ServerName", "ToolName", "Arguments"}
	if obj["server"] != nil || obj["tool"] != nil {
		if obj["ServerName"] != nil || obj["ToolName"] != nil {
			return registryID, rawInput
		}
		keys = [3]string{"server", "tool", "arguments"}
	}
	if json.Unmarshal(obj[keys[0]], &server) != nil || server == "" {
		return registryID, rawInput
	}
	// AGY can put the hosted tool name only in the structured call ID.
	if obj["ServerName"] != nil && obj["ToolName"] == nil && server == HostedServerName && id.MCPServer == server &&
		id.Strength == 4 {
		tool = id.MCPTool
	} else if json.Unmarshal(obj[keys[1]], &tool) != nil ||
		tool == "" {
		return registryID, rawInput
	}
	inner := obj[keys[2]]
	if ResolveRegistryToolID(ToolIdentity{MCPServer: server, MCPTool: tool}) != registryID ||
		decodeInput(inner) == nil {
		return registryID, rawInput
	}
	return registryID, inner
}

var builtinAliases = func() map[string]ToolIdentity {
	aliases := make(map[string]ToolIdentity)
	add := func(category ToolCategory, id, names string) {
		for name := range strings.FieldsSeq(names) {
			aliases[name] = ToolIdentity{Category: category, CanonicalToolID: id}
		}
	}
	add(CategoryExecute, "Bash", "bash shell execute run_shell_command exec_command shell_command")
	add(CategoryRead, "Read", "read read_file view_file readfile")
	add(CategoryWrite, "Write", "write write_file write_to_file writefile")
	add(CategoryEdit, "Edit", "edit replace edit_file apply_patch multiedit")
	add(CategoryEdit, "NotebookEdit", "notebookedit")
	add(CategoryDelete, "Delete", "delete delete_file")
	add(CategoryMove, "Move", "move move_file rename")
	add(CategorySearch, "Grep", "grep search search_file_content grep_search")
	add(CategorySearch, "Glob", "glob list_directory list_dir ls find_by_name")
	add(CategorySearch, "WebSearch", "websearch web_search google_web_search")
	add(CategoryFetch, "WebFetch", "fetch webfetch web_fetch read_url_content")
	add(CategorySubagent, "Agent", "agent subagent spawn_agent")
	add(CategoryTask, "Task", "task")
	add(CategoryTask, "TodoWrite", "todowrite update_plan update_steps")
	add(CategoryThink, "Think", "think thought")
	add(CategoryMCP, "", "mcp")
	return aliases
}()

// InferCanonicalIdentity does not consult the registry or infer permissions from provider prose.
func InferCanonicalIdentity(in IdentityInput) ToolIdentity {
	args := decodeInput(in.RawInput)
	id, ok := mcpIdentity(in, args)
	if !ok {
		id = builtinIdentity(in, args)
	}
	id.ToolKind = in.ToolKind
	if in.IsResult || in.ToolError || len(in.RawResult) > 0 {
		id.Outcome = ExtractHostedResultOutcome(in.RawResult, in.ToolError)
	}
	id.Visibility = VisibilityVisible
	if id.Category == CategoryRead {
		id.Visibility = classifyRead(id.Outcome, id.Target, in)
		id.Target = cleanTarget(id.Target, cmp.Or(in.WorktreeRoot, in.WorkspaceRoot))
	}
	id.Target = capRunes(oneLine(redact.String(id.Target)), 256)
	return id
}

func builtinIdentity(in IdentityInput, args map[string]any) ToolIdentity {
	name := cmp.Or(in.ProviderToolName, in.ToolName, in.Title)
	id, named := builtinAliases[strings.ToLower(name)]
	if !named {
		id = builtinAliases[in.ToolKind]
	}
	id.Category = cmp.Or(id.Category, CategoryOther)
	id.Target = builtinTarget(id.Category, args, cmp.Or(in.WorktreeRoot, in.WorkspaceRoot))
	switch {
	case named && (in.ProviderToolName != "" || in.ToolName != "") &&
		(id.Target != "" || len(args) > 0 && (id.Category == CategoryTask || id.Category == CategorySubagent || id.Category == CategoryThink)):
		id.Strength = 4
	case in.ToolKind != "" && id.Target != "":
		id.Strength = 3
	case named || name != "" && !strings.ContainsAny(name, " \t\n/"):
		id.Strength = 2
	case name != "" || in.ToolKind != "":
		id.Strength = 1
	default:
		id.Category = ""
	}
	return id
}

func cleanTarget(path, root string) string {
	if path == "" {
		return ""
	}
	if filepath.IsAbs(path) && filepath.IsAbs(root) {
		if relative, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(relative) {
			return relative
		}
	}
	return filepath.Clean(path)
}

func builtinTarget(category ToolCategory, args map[string]any, root string) string {
	switch category {
	case CategoryRead, CategoryWrite, CategoryEdit, CategoryDelete:
		path := textArg(args, "file_path", "filePath", "Path", "path", "TargetFile", "AbsolutePath", "notebook_path")
		if category == CategoryRead {
			return path
		}
		return cleanTarget(path, root)
	case CategoryMove:
		src := cleanTarget(textArg(args, "source", "from", "old_path", "SourcePath"), root)
		dst := cleanTarget(textArg(args, "destination", "to", "new_path", "DestinationPath"), root)
		if src != "" && dst != "" {
			return src + " → " + dst
		}
		return cmp.Or(src, dst)
	case CategorySearch:
		return cmp.Or(
			textArg(args, "pattern", "query", "Query"),
			cleanTarget(textArg(args, "path", "SearchPath", "DirectoryPath"), root),
		)
	case CategoryFetch:
		u, err := url.Parse(textArg(args, "url", "Url", "uri"))
		if err != nil || u.Host == "" {
			return ""
		}
		u.User, u.RawQuery, u.Fragment, u.ForceQuery = nil, "", "", false
		return u.String()
	case CategoryExecute:
		command := textArg(args, "command", "CommandLine", "cmd")
		if index := strings.IndexAny(command, "\n\r"); index >= 0 {
			line := strings.TrimSpace(command[:index])
			for _, quote := range []string{"\"", "'"} {
				if strings.Count(line, quote)%2 == 1 {
					return line + "…" + quote
				}
			}
			return line + "…"
		}
		return command
	}
	return ""
}

var schemaPath = regexp.MustCompile(`/mcp/[^/]+/[^/]+\.json$`)
var agyCache = regexp.MustCompile(`/\.local/share/agy-[^/]+/(.*/)?mcp/`)

// ClassifyInternalSchemaRead defaults to visible when replay lacks a trusted workspace root.
func ClassifyInternalSchemaRead(
	category ToolCategory,
	outcome ToolOutcome,
	target, workspaceRoot string,
	knownWorkspaceRoot bool,
) ToolVisibility {
	if category != CategoryRead {
		return VisibilityVisible
	}
	return classifyRead(
		outcome,
		target,
		IdentityInput{WorkspaceRoot: workspaceRoot, KnownWorkspaceRoot: knownWorkspaceRoot},
	)
}

func withinRoot(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(relative)
}

func classifyRead(outcome ToolOutcome, target string, in IdentityInput) ToolVisibility {
	if !in.KnownWorkspaceRoot || !filepath.IsAbs(in.WorkspaceRoot) || target == "" || failureVisible(outcome) {
		return VisibilityVisible
	}
	path := filepath.Clean(target)
	if !filepath.IsAbs(path) {
		path = filepath.Join(cmp.Or(in.WorktreeRoot, in.WorkspaceRoot), path)
	}
	if withinRoot(in.WorkspaceRoot, path) || in.WorktreeRoot != "" && withinRoot(in.WorktreeRoot, path) {
		return VisibilityVisible
	}
	slash := filepath.ToSlash(path)
	if schemaPath.MatchString(slash) &&
		(agyCache.MatchString(slash) || in.CompozyHome == "" && strings.Contains(slash, "/.compozy/") ||
			filepath.IsAbs(in.CompozyHome) && withinRoot(in.CompozyHome, path)) {
		return VisibilityInternal
	}
	return VisibilityVisible
}

func failureVisible(outcome ToolOutcome) bool {
	return outcome == OutcomeDeclined || outcome == OutcomeTimedOut || outcome == OutcomeFailed
}

// MergeIdentity ranks display facts separately from terminal results and exact permission decisions.
func MergeIdentity(prev, next ToolIdentity) ToolIdentity {
	merged := prev
	if next.Strength > prev.Strength {
		merged = next
	} else if next.Strength == prev.Strength {
		merged.CanonicalToolID = cmp.Or(prev.CanonicalToolID, next.CanonicalToolID)
		merged.Category = cmp.Or(prev.Category, next.Category)
		merged.ToolKind = cmp.Or(prev.ToolKind, next.ToolKind)
		merged.MCPServer = cmp.Or(prev.MCPServer, next.MCPServer)
		merged.MCPTool = cmp.Or(prev.MCPTool, next.MCPTool)
		merged.Target = cmp.Or(prev.Target, next.Target)
	}
	merged.Outcome = cmp.Or(next.Outcome, prev.Outcome)
	if (prev.Outcome == OutcomeDeclined || prev.Outcome == OutcomeTimedOut || prev.Outcome == OutcomeCanceled) &&
		(next.Outcome == OutcomeFailed || next.Outcome == OutcomeCompleted) {
		merged.Outcome = prev.Outcome
	}
	merged.Visibility = cmp.Or(merged.Visibility, next.Visibility, prev.Visibility)
	if next.Visibility == VisibilityInternal && next.Target != "" && next.Target == merged.Target {
		merged.Visibility = VisibilityInternal
	}
	if failureVisible(merged.Outcome) {
		merged.Visibility = VisibilityVisible
	}
	return merged
}

// PermissionOutcome classifies a decision after the caller verifies the call ID.
func PermissionOutcome(decision, resolvedBy, originalDenialActor string) ToolOutcome {
	switch {
	case resolvedBy == "timeout" || resolvedBy == "repeat_denied" && originalDenialActor == "timeout":
		return OutcomeTimedOut
	case resolvedBy == "repeat_denied":
		return OutcomeDeclined
	case decision == "canceled":
		return OutcomeCanceled
	case decision == "reject-once" || decision == "reject-always":
		switch resolvedBy {
		case "user", "operator", "policy", "rule":
			return OutcomeDeclined
		}
	}
	return ""
}

// ExtractHostedResultOutcome accepts either an ACP rawOutput envelope or its retained contents.
func ExtractHostedResultOutcome(rawResult json.RawMessage, toolError bool) ToolOutcome {
	var envelope struct {
		RawOutput json.RawMessage `json:"rawOutput"`
		Output    json.RawMessage `json:"raw_output"`
	}
	if json.Unmarshal(rawResult, &envelope) == nil {
		if envelope.RawOutput != nil {
			rawResult = envelope.RawOutput
		} else if envelope.Output != nil {
			rawResult = envelope.Output
		}
	}
	type failure struct {
		Code    string   `json:"code"`
		Reasons []string `json:"reason_codes"`
	}
	var result struct {
		IsError    bool `json:"isError"`
		Structured struct {
			Error *failure `json:"error"`
		} `json:"structuredContent"`
		Error *failure `json:"error"`
	}
	if json.Unmarshal(rawResult, &result) == nil {
		if err := cmp.Or(result.Structured.Error, result.Error); err != nil {
			outcome := OutcomeFailed
			for _, code := range append(err.Reasons, err.Code) {
				switch code {
				case "approval_timed_out":
					return OutcomeTimedOut
				case "approval_canceled":
					outcome = OutcomeCanceled
				case "policy_denied",
					"approval_self_denied",
					"self_target_denied",
					"session_denied",
					"workspace_access_denied",
					"hook_denied",
					"visibility_denied":
					if outcome != OutcomeCanceled {
						outcome = OutcomeDeclined
					}
				}
			}
			return outcome
		}
	}
	if toolError || result.IsError {
		return OutcomeFailed
	}
	return OutcomeCompleted
}
