package loop

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/compozy/compozy/internal/loop/dsl"
)

// maxMonitorSessionTargets bounds one wait's rendered session list, matching the linter's
// documented limit for the same list.
const maxMonitorSessionTargets = 32

// monitorHeadPattern matches a complete or abbreviated commit id.
var monitorHeadPattern = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)

// renderMonitorWait materializes the monitor's runtime-selected fields before the
// spec is persisted with the wait, so a restart re-arms exactly what this run saw.
func renderMonitorWait(
	eval *controlEvalContext,
	node dsl.Node,
	output GenerationOutput,
	outputs []GenerationOutput,
	params *dsl.WaitParams,
) error {
	if params == nil || params.Monitor == nil {
		return nil
	}
	namespace, err := waitRuntimeNamespace(eval, node, output, outputs)
	if err != nil {
		return err
	}
	monitor := params.Monitor
	monitor.Kind = strings.TrimSpace(monitor.Kind)
	monitor.Until = strings.TrimSpace(monitor.Until)
	monitor.States = trimMonitorStates(monitor.States)
	var renderErr error
	if monitor.TerminalID, renderErr = renderMonitorString(
		node, "params.monitor.terminal_id", monitor.TerminalID, namespace,
	); renderErr != nil {
		return renderErr
	}
	if monitor.Pattern, renderErr = renderMonitorString(
		node, "params.monitor.pattern", monitor.Pattern, namespace,
	); renderErr != nil {
		return renderErr
	}
	if monitor.Delay, renderErr = renderMonitorString(
		node, "params.monitor.delay", monitor.Delay, namespace,
	); renderErr != nil {
		return renderErr
	}
	if monitor.Branch, renderErr = renderMonitorString(
		node, "params.monitor.branch", monitor.Branch, namespace,
	); renderErr != nil {
		return renderErr
	}
	if err := renderMonitorHead(node, monitor, namespace); err != nil {
		return err
	}
	targets, err := renderMonitorTargets(node, monitor.Targets, namespace)
	if err != nil {
		return err
	}
	if monitor.Kind == dsl.MonitorKindSession {
		if err := validateRenderedMonitorTargets(node, targets); err != nil {
			return err
		}
	}
	monitor.Targets = targets
	return nil
}

// renderMonitorHead materializes the commit that the wait is about. A declared head that renders to
// something else must not fall back to a wait on every commit.
func renderMonitorHead(node dsl.Node, monitor *dsl.MonitorWait, namespace map[string]any) error {
	if strings.TrimSpace(monitor.Head) == "" {
		monitor.Head = ""
		return nil
	}
	rendered, err := renderMonitorString(node, "params.monitor.head", monitor.Head, namespace)
	if err != nil {
		return err
	}
	rendered = strings.TrimSpace(rendered)
	if !monitorHeadPattern.MatchString(rendered) {
		return fmt.Errorf(
			"%w: wait node %q monitor head must resolve to a commit id of 7 to 64 hexadecimal characters",
			ErrValidation, node.ID,
		)
	}
	monitor.Head = rendered
	return nil
}

// validateRenderedMonitorTargets enforces the linter's session target range on the rendered
// list, which a templated definition cannot prove until it expands.
func validateRenderedMonitorTargets(node dsl.Node, targets []string) error {
	if len(targets) == 0 {
		return fmt.Errorf(
			"%w: wait node %q monitor targets must resolve to at least one session id",
			ErrValidation, node.ID,
		)
	}
	if len(targets) > maxMonitorSessionTargets {
		return fmt.Errorf(
			"%w: wait node %q monitor targets must resolve to at most %d sessions",
			ErrValidation, node.ID, maxMonitorSessionTargets,
		)
	}
	return nil
}

func waitRuntimeNamespace(
	eval *controlEvalContext,
	node dsl.Node,
	output GenerationOutput,
	outputs []GenerationOutput,
) (map[string]any, error) {
	namespace, err := runtimeNamespaceWithHistory(
		eval.run,
		eval.generation,
		eval.resolved.Definition.Graph,
		eval.topology,
		outputs,
		eval.history,
		node.ID,
		output.ItemIndex,
	)
	if err != nil {
		return nil, err
	}
	return namespace, nil
}

func renderMonitorString(
	node dsl.Node,
	field string,
	value string,
	namespace map[string]any,
) (string, error) {
	if strings.TrimSpace(value) == "" || !strings.Contains(value, "{{") {
		return value, nil
	}
	rendered, err := renderActionParam(fmt.Sprintf("nodes.%s.%s", node.ID, field), value, namespace)
	if err != nil {
		return "", fmt.Errorf("loop: render wait node %q %s: %w", node.ID, field, err)
	}
	text, ok := rendered.(string)
	if !ok {
		return "", fmt.Errorf("%w: wait node %q %s must resolve to a string", ErrValidation, node.ID, field)
	}
	return text, nil
}

func renderMonitorTargets(
	node dsl.Node,
	targets []string,
	namespace map[string]any,
) ([]string, error) {
	rendered := make([]string, 0, len(targets))
	for index, target := range targets {
		if !strings.Contains(target, "{{") {
			rendered = append(rendered, target)
			continue
		}
		value, err := renderActionParam(
			fmt.Sprintf("nodes.%s.params.monitor.targets[%d]", node.ID, index),
			target,
			namespace,
		)
		if err != nil {
			return nil, fmt.Errorf("loop: render wait node %q monitor targets: %w", node.ID, err)
		}
		switch typed := value.(type) {
		case string:
			if trimmed := strings.TrimSpace(typed); trimmed != "" {
				rendered = append(rendered, trimmed)
			}
		case []string:
			rendered = append(rendered, typed...)
		case []any:
			for _, item := range typed {
				text, ok := item.(string)
				if !ok {
					return nil, fmt.Errorf(
						"%w: wait node %q monitor targets must contain session id strings",
						ErrValidation, node.ID,
					)
				}
				rendered = append(rendered, text)
			}
		default:
			return nil, fmt.Errorf(
				"%w: wait node %q monitor targets must resolve to a session id list",
				ErrValidation, node.ID,
			)
		}
	}
	normalized := make([]string, 0, len(rendered))
	for _, target := range rendered {
		if trimmed := strings.TrimSpace(target); trimmed != "" {
			normalized = append(normalized, trimmed)
		}
	}
	return normalized, nil
}

// trimMonitorStates folds authored padding into the state vocabulary the watcher compares.
func trimMonitorStates(states []string) []string {
	trimmed := make([]string, 0, len(states))
	for _, state := range states {
		if value := strings.TrimSpace(state); value != "" {
			trimmed = append(trimmed, value)
		}
	}
	return trimmed
}
