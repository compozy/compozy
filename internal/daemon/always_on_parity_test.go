package daemon_test

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/spec"
	"github.com/compozy/compozy/internal/cli"
	"github.com/compozy/compozy/internal/tools/builtin"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cobra"
)

// IT-032. Select the same feature families from both routers and the API registry.
var alwaysOnRoute = regexp.MustCompile(
	`^/api/(native-apps|first-tasks|agent-imports|automation/(jobs|triggers|runs|discarded|trigger-templates)|` +
		`agent-instances/\{id\}/(computer-move|follow-ups|goals|day-cards|occurrences)|` +
		`agent-instance-moves/\{id\}|agents/\{name\}/(deliveries|memory/changes))(/|$)|` +
		`^/api/agent-instances/\{id\}/(check|check-ins|reports|proposal-kinds)$|` +
		`^/api/workspaces/\{workspace_id\}/sessions/\{session_id\}/(goal|notices/seen)$`,
)

var ginParameter = regexp.MustCompile(`/:(\w+)`)

func alwaysOnRouter(engine *gin.Engine) map[string]bool {
	routes := map[string]bool{}
	for _, r := range engine.Routes() {
		path := ginParameter.ReplaceAllString(r.Path, "/{$1}")
		if alwaysOnRoute.MatchString(path) {
			routes[r.Method+" "+path] = true
		}
	}
	return routes
}

// Person-only operations have no native tool. A receipt requires input in the window that shows the notice.
var personCommands = map[string]string{
	"startAgentInstanceMove":   "agent instance move-to-computer",
	"cancelAgentInstanceMove":  "agent instance move-to-computer cancel",
	"restoreAgentInstanceMove": "agent instance move-to-computer restore-here",
	"listAgentImportSources":   "agent import", "planAgentImport": "agent import", "applyAgentImport": "agent import",
	"listFirstTasks": "first-task list", "startFirstTask": "first-task run", "getFirstTaskRun": "first-task show",
	"cancelFirstTaskRun": "first-task cancel", "suggestFirstTaskRoutine": "first-task routine",
	"replayAutomationDiscardedEvent": "automation discarded run", "undoAgentMemoryChange": "agent memory undo",
	"nativeAppAllow": "native-apps allow", "nativeAppRevoke": "native-apps revoke", "nativeAppStop": "native-apps stop",
	"markSessionNoticeSeen": "",
}

func alwaysOnNames(op *spec.OperationSpec) (command, tool string) {
	if command, ok := personCommands[op.OperationID]; ok {
		return command, ""
	}
	path := strings.TrimPrefix(op.Path, "/api/")
	group, tail, _ := strings.Cut(path, "/")
	switch group {
	case "automation":
		return automationNames(op.Method, tail)
	case "native-apps":
		if tail == "grants" {
			tail = "list"
		}
		return "native-apps " + tail, "native_app_" + tail
	case "agent-instance-moves":
		return "agent instance move-to-computer status", "agent_instance_move_status"
	case "agent-instances":
		if tail == "{id}/computer-move/preflight" {
			return "agent instance move-to-computer", "agent_instance_move_propose"
		}
		name := strings.TrimPrefix(tail, "{id}/")
		if strings.HasPrefix(name, "follow-ups") {
			verb := map[string]string{"GET": "list", "POST": "add", "PATCH": "update"}[op.Method]
			return "agent instance follow-ups " + strings.ReplaceAll(verb, "update", "reschedule"), "follow_up_" + verb
		}
		if name == "occurrences/{occurrence}" {
			name = "occurrence"
		}
		return "agent instance " + name, "agent_instance_" + strings.ReplaceAll(name, "-", "_")
	case "agents":
		name := strings.ReplaceAll(strings.TrimPrefix(tail, "{name}/"), "/", " ")
		return "agent " + name, "agent_" + strings.ReplaceAll(name, " ", "_")
	case "workspaces":
		if op.Method == "GET" {
			return "session goal status", "goal_get"
		}
		return "session goal set", "goal_control"
	}
	return "", ""
}

func automationNames(method, tail string) (command, tool string) {
	owner, action, _ := strings.Cut(tail, "/")
	root := "automation " + owner
	switch action {
	case "{id}/discarded":
		return root + " discarded list", "automation_discarded_events"
	case "{id}/precheck/test":
		return root + " precheck test", "automation_precheck_test"
	case "{id}/runs":
		action = "history"
	case "{id}":
		action = map[string]string{"GET": "get", "PATCH": "update", "DELETE": "delete"}[method]
	case "":
		if owner == "trigger-templates" {
			return "automation triggers templates", "automation_trigger_templates"
		}
		action = map[string]string{"GET": "list", "POST": "create"}[method]
	default:
		action = strings.TrimPrefix(action, "{id}/")
	}
	command = root + " " + action
	if action == "list" && owner != "jobs" {
		command = root
	}
	return command, "automation_" + owner + "_" + action
}

// Each generated method must send the registered path and HTTP verb. SDK names alone cannot detect a stale route.
func sdkMethods(t *testing.T, glob, signature, end string) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "sdk", glob))
	if err != nil || len(files) == 0 {
		t.Fatalf("SDK files for %s: %v, %v", glob, files, err)
	}
	methods := map[string]string{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range strings.Split(string(data), signature)[1:] {
			name, _, ok := strings.Cut(part, end)
			if !ok {
				continue
			}
			methods[name] = part
		}
	}
	return methods
}

func assertAlwaysOnParity(t *testing.T, httpRoutes, udsRoutes map[string]bool) {
	t.Helper()
	root := cli.NewRootCommand()
	tools := map[string][]byte{}
	descriptors := builtin.NativeDescriptors()
	for i := range descriptors {
		tools[descriptors[i].ID.String()] = descriptors[i].InputSchema
	}
	goMethods := sdkMethods(t, "go/client/operations_*_gen.go", "func (c *Client) ", "(")
	tsMethods := sdkMethods(t, "client/src/generated/sdk/sdk.gen.ts", "  public ", "<")
	seen := map[string]bool{}
	operations := spec.Operations()
	for i := range operations {
		op := &operations[i]
		if !alwaysOnRoute.MatchString(op.Path) {
			continue
		}
		key := op.Method + " " + op.Path
		if seen[op.OperationID] {
			t.Errorf("duplicate operation %s", op.OperationID)
		}
		seen[op.OperationID] = true
		if strings.HasPrefix(op.Path, "/api/native-apps/desktop-relay") {
			if httpRoutes[key] || !udsRoutes[key] || !slices.Equal(op.Transports, []spec.Transport{spec.TransportUDS}) {
				t.Errorf("%s must stay local to the desktop relay", key)
			}
			delete(udsRoutes, key)
			continue
		}
		if !httpRoutes[key] || !udsRoutes[key] || !slices.Contains(op.Transports, spec.TransportHTTP) ||
			!slices.Contains(op.Transports, spec.TransportUDS) {
			t.Errorf("%s needs HTTP and UDS", key)
		}
		delete(httpRoutes, key)
		delete(udsRoutes, key)
		assertAlwaysOnClients(t, op, root, tools, goMethods, tsMethods)
	}
	for name := range personCommands {
		if !seen[name] {
			t.Errorf("obsolete person-only exception %s", name)
		}
	}
	if len(httpRoutes)+len(udsRoutes) > 0 {
		t.Errorf("routes without operations: HTTP %v, UDS %v", httpRoutes, udsRoutes)
	}
}

func assertAlwaysOnClients(
	t *testing.T,
	op *spec.OperationSpec,
	root *cobra.Command,
	tools map[string][]byte,
	goMethods, tsMethods map[string]string,
) {
	t.Helper()
	key := op.Method + " " + op.Path
	command, tool := alwaysOnNames(op)
	schema, found := tools["compozy__"+tool]
	_, person := personCommands[op.OperationID]
	if person && command == "" {
		if op.AppAccess != spec.AppAccessDenied {
			t.Errorf("%s: apps must not submit a receipt for the operator", key)
		}
	} else {
		cmd, args, err := root.Find(strings.Fields(command))
		if err != nil || len(args) != 0 || command == "" || !cmd.Runnable() ||
			cmd.CommandPath() != root.Name()+" "+command {
			t.Errorf("%s: missing CLI command %q: %v", key, command, err)
		} else if tool == "follow_up_update" || tool == "follow_up_add" {
			assertFollowUpFields(t, op, cmd, schema)
		}
	}
	if !person && !found {
		t.Errorf("%s: missing native tool compozy__%s", key, tool)
	}
	name := op.OperationID
	if name == "" {
		t.Fatalf("%s: empty operation ID", key)
	}
	goBody := goMethods[strings.ToUpper(name[:1])+name[1:]]
	if !strings.Contains(goBody, `path := "`+op.Path+`"`) ||
		!strings.Contains(goBody, `doContent(ctx, "`+op.Method+`"`) {
		t.Errorf("%s: missing Go SDK operation %s", key, name)
	}
	tsBody := tsMethods[name]
	if !strings.Contains(tsBody, `url: "`+op.Path+`"`) ||
		!strings.Contains(tsBody, ")."+strings.ToLower(op.Method)+"<") {
		t.Errorf("%s: missing TypeScript SDK operation %s", key, name)
	}
}

func assertFollowUpFields(t *testing.T, op *spec.OperationSpec, cmd *cobra.Command, schema []byte) {
	t.Helper()
	var input struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(schema, &input); err != nil {
		t.Fatalf("%s: native input schema: %v", op.OperationID, err)
	}
	body := reflect.TypeOf(op.RequestBody)
	if body == nil || body.Kind() != reflect.Struct {
		t.Fatalf("%s: unexpected request body %T", op.OperationID, op.RequestBody)
	}
	fields := map[string]bool{}
	for _, field := range reflect.VisibleFields(body) {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		fields[name] = true
	}
	for field, flag := range map[string]string{
		"expects": "expects", "due_at": "due", "due_date_only": "due", "timezone": "due",
	} {
		_, native := input.Properties[field]
		if !fields[field] || !native || cmd.Flags().Lookup(flag) == nil {
			t.Errorf("%s: field %q needs an API field, a native input and CLI --%s", op.OperationID, field, flag)
		}
	}
	complete, ok := cmd.GetFlagCompletionFunc("expects")
	if !ok {
		t.Fatalf("%s: missing --expects completion", op.OperationID)
	}
	want := input.Properties["expects"].Enum
	slices.Sort(want)
	got, directive := complete(cmd, nil, "")
	if !slices.Equal(want, []string{"approval", "item", "reply"}) || !slices.Equal(got, want) ||
		directive != cobra.ShellCompDirectiveNoFileComp {
		t.Errorf("%s: --expects completion %v (%v), native enum %v", op.OperationID, got, directive, want)
	}
}
