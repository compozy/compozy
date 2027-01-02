package builtin

import (
	"sync"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	observeObserveKey = "observe"
)

const (
	listLogsKey      = "events"
	observeHealthKey = "health"
)

var observeTools = sync.OnceValue(func() []toolspkg.Descriptor {
	return []toolspkg.Descriptor{
		nativeDescriptor(
			toolspkg.ToolIDDaemonRestarts,
			"daemon_restarts",
			"Restart reports",
			"Read recent daemon restarts. Specify restart_id for one report. Use next_cursor as cursor for the next page. "+
				"Only hidden.items counts items outside your scope.",
			restartReportSchema,
			toolspkg.RiskRead,
			true,
			false,
			false,
			[]toolspkg.ToolsetID{
				toolspkg.ToolsetIDObserve,
			},
			[]string{"restart", "daemon"},
			[]string{"restart report", "interrupted sessions"},
		),
		nativeDescriptor(
			toolspkg.ToolIDDaemonRestartImpact,
			"daemon_restart_impact",
			"Restart impact",
			"Read the effects of a daemon restart and the reasons to wait. "+
				"Items outside your scope appear only in hidden.items.",
			emptyInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDObserve},
			[]string{"restart", "daemon"},
			[]string{"restart impact", "when idle"},
		),
		nativeDescriptor(
			toolspkg.ToolIDListLogs,
			"logs",
			"Logs",
			"Read redacted runtime logs through the logs query surface. "+
				"The result is one page. When truncated is true, more rows match: send the returned cursor.",
			listLogsInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDObserve},
			[]string{"logs", listLogsKey},
			[]string{"runtime logs", "log events"},
		),
		withResultViews(nativeDescriptor(
			toolspkg.ToolIDObserveMetrics,
			"observe_metrics",
			"Observe Metrics",
			"Read daemon observability health and metrics through the current observe surface.",
			emptyInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDObserve},
			[]string{observeObserveKey, "metrics", observeHealthKey},
			[]string{"observe health", "runtime metrics"},
		), observeMetricsCompactOutputSchema, `{"type":"object"}`),
		nativeDescriptor(
			toolspkg.ToolIDObserveSearch,
			"observe_search",
			"Observe Search",
			"Search redacted observability events using current observe filters. One call reads up to 50,000 rows. "+
				"When truncated is true, more rows remain, also after a result without matches: send the returned cursor.",
			observeSearchInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDObserve},
			[]string{observeObserveKey, descriptorKeywordSearch},
			[]string{"observe search", "search runtime events"},
		),
	}
})

func observeDescriptors() []toolspkg.Descriptor {
	return observeTools()
}

const restartReportSchema = `{
 "type":"object",
 "properties":{
 "restart_id":{"type":"string","minLength":1},
 "limit":{"type":"integer","minimum":1,"maximum":50,"description":"Entries per page. The default is 20."},
 "cursor":{"type":"string","description":"The next_cursor value from the preceding page of this report."}
 },
 "additionalProperties":false
}`

const listLogsInputSchema = `{
	"type":"object",
	"properties":{
		"workspace":{"type":"string"},
		"session_id":{"type":"string"},
		"agent_name":{"type":"string"},
		"type":{"type":"string"},
		"run":{"type":"string"},
		"actor_kind":{"type":"string"},
		"actor_id":{"type":"string"},
		"provider":{"type":"string"},
		"outcome":{"type":"string"},
		"component":{"type":"string"},
		"error_only":{"type":"boolean"},
		"after_seq":{"type":"integer","description":"The first rows after this sequence. Continue with next_after_seq."},
		"before_seq":{"type":"integer","description":"The newest rows before this sequence. Continue with next_before_seq."},
		"since":{"type":"string"},
		"limit":{"type":"integer","description":"Rows in one page. Omitted or zero uses 200. The maximum is 1000."}
	},
	"additionalProperties":false
}`

const observeSearchInputSchema = `{
	"type":"object",
	"required":["query"],
	"properties":{
		"workspace":{"type":"string"},
		"query":{"type":"string"},
		"session_id":{"type":"string"},
		"agent_name":{"type":"string"},
		"type":{"type":"string"},
		"run":{"type":"string"},
		"actor_kind":{"type":"string"},
		"actor_id":{"type":"string"},
		"provider":{"type":"string"},
		"outcome":{"type":"string"},
		"component":{"type":"string"},
		"error_only":{"type":"boolean"},
		"after_seq":{"type":"integer","description":"Search forward from this sequence. Continue with next_after_seq."},
		"before_seq":{"type":"integer","description":"Search back from this sequence. Continue with next_before_seq."},
		"since":{"type":"string"},
		"limit":{"type":"integer","description":"Matches in one result. Omitted or zero uses 200. The maximum is 1000."}
	},
	"additionalProperties":false
}`
