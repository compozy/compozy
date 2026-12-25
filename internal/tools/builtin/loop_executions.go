package builtin

import (
	"sync"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

var loopExecutionTools = sync.OnceValue(func() []toolspkg.Descriptor {
	return []toolspkg.Descriptor{
		nativeLoopDescriptor(
			toolspkg.ToolIDLoopExecutions, "loop_executions", "Loop Executions",
			"List execution attempts in the caller workspace, optionally filtered by run, node, kind or status. "+
				"Follow page.next_cursor with the same scope and filters; page.total counts every match.",
			loopExecutionsInputSchema, toolspkg.RiskRead, true, false,
			[]string{loopKey, "executions", descriptorKeywordStatus},
			[]string{"loop attempts", "execution history", "queued executions"},
		),
		nativeLoopDescriptor(
			toolspkg.ToolIDLoopExecutionResult, "loop_execution_result", "Loop Execution Result",
			`Read one page of an execution result. Set encoding to "text" to read the page as text. `+
				"With base64, decode data_base64 and combine the pages before you decode text. "+
				"Offsets are bytes. Continue at next_offset until eof.",
			loopExecutionResultInputSchema, toolspkg.RiskRead, true, false,
			[]string{loopKey, "executions", "result"},
			[]string{"execution result", "read attempt output"},
		),
		nativeLoopDescriptor(
			toolspkg.ToolIDLoopNodesRequeue, "loop_nodes_requeue", "Loop Nodes Requeue",
			"Requeue every quarantined node of a Loop run matching one quarantine reason.",
			loopBulkQuarantineInputSchema, toolspkg.RiskMutating, false, false,
			[]string{loopKey, descriptorKeywordNode, "requeue"},
			[]string{"bulk requeue quarantined nodes", "clear quarantine by reason"},
		),
		nativeLoopDescriptor(
			toolspkg.ToolIDLoopNodesCancel, "loop_nodes_cancel", "Loop Nodes Cancel",
			"Cancel every quarantined node of a Loop run matching one quarantine reason.",
			loopBulkQuarantineInputSchema, toolspkg.RiskDestructive, false, true,
			[]string{loopKey, descriptorKeywordNode, descriptorKeywordCancel, descriptorKeywordDestructive},
			[]string{"bulk cancel quarantined nodes", "cancel quarantine by reason"},
		),
		nativeLoopDescriptor(
			toolspkg.ToolIDLoopNodesAmend, "loop_nodes_amend", "Loop Nodes Amend",
			"Amend watch event subscriptions on every quarantined node of a Loop run matching one reason.",
			loopBulkQuarantineAmendInputSchema, toolspkg.RiskMutating, false, false,
			[]string{loopKey, descriptorKeywordNode, "amend"},
			[]string{"bulk amend quarantined watch nodes", "update retired watch events"},
		),
	}
})

const loopExecutionsInputSchema = `{
	"type":"object","additionalProperties":false,
	"properties":{
		"workspace":{"type":"string"},
		"run_id":{"type":"string","minLength":1},
		"node_id":{"type":"string","minLength":1},
		"kind":{"type":"array","items":{"type":"string","enum":["coordinator","worker","goal_segment"]}},
		"status":{"type":"string","enum":["queued","claimed","starting","running",
			"completed","failed","canceled","needs_attention","superseded"]},
		"cursor":{"type":"string","description":"Opaque continuation cursor; reuse the same scope and filters."},
		"limit":{"type":"integer","minimum":0,"maximum":200,"description":"Page size; omitted or 0 uses 50."}
	}
}`

const loopExecutionResultInputSchema = `{
	"type":"object","required":["run_id","execution_id"],"additionalProperties":false,
	"properties":{
		"workspace":{"type":"string"},
		"run_id":{"type":"string","minLength":1},
		"execution_id":{"type":"string","minLength":1},
		"offset":{"type":"integer","minimum":0},
		"limit":{"type":"integer","minimum":0,"maximum":65536,"description":"Byte page size; omitted or 0 uses 65536."},
		"encoding":{"type":"string","enum":["text","base64"],"description":"` + pageEncodingDescription + `"}
	}
}`

const loopBulkQuarantineInputSchema = `{
	"type":"object","required":["run_id","reason"],"additionalProperties":false,
	"properties":{
		"workspace":{"type":"string"},
		"run_id":{"type":"string","minLength":1},
		"reason":{"type":"string","minLength":1},
		"note":{"type":"string"},
		"limit":{"type":"integer","minimum":1,"maximum":200}
	}
}`

const loopBulkQuarantineAmendInputSchema = `{
	"type":"object","required":["run_id","reason","events"],"additionalProperties":false,
	"properties":{
		"workspace":{"type":"string"},
		"run_id":{"type":"string","minLength":1},
		"reason":{"type":"string","minLength":1},
		"note":{"type":"string"},
		"limit":{"type":"integer","minimum":1,"maximum":200},
		"events":{
			"type":"array","minItems":1,
			"items":{
				"type":"object","required":["kind"],"additionalProperties":false,
				"properties":{
					"kind":{"type":"string","minLength":1},
					"filter":{"type":"string"}
				}
			}
		}
	}
}`

const loopExecutionsOutputSchema = `{
	"type":"object","required":["executions","page"],"additionalProperties":false,
	"properties":{
		"executions":{"type":"array","items":{
			"type":"object","additionalProperties":false,
			"required":["profile_id","workspace_id","id","loop_run_id","kind","generation","node_id","item_index",
				"attempt","status","session_id","tokens_used","queued_at","started_at","ended_at","failure_kind",
				"error","has_result","previous_execution_id"],
			"properties":{
				"profile_id":{"type":"string"},"workspace_id":{"type":"string"},
				"id":{"type":"string"},"loop_run_id":{"type":"string"},
				"kind":{"type":"string","enum":["coordinator","worker","goal_segment"]},
				"generation":{"type":["integer","null"]},"node_id":{"type":["string","null"]},
				"item_index":{"type":["integer","null"]},"attempt":{"type":"integer"},
				"status":{"type":"string","enum":["queued","claimed","starting","running",
			"completed","failed","canceled","needs_attention","superseded"]},
				"session_id":{"type":["string","null"]},"tokens_used":{"type":"integer"},
				"queued_at":{"type":"string","format":"date-time"},
				"started_at":{"type":["string","null"],"format":"date-time"},
				"ended_at":{"type":["string","null"],"format":"date-time"},
				"failure_kind":{"type":"string"},"error":{"type":["string","null"]},
				"has_result":{"type":"boolean"},"previous_execution_id":{"type":["string","null"]}
			}
		}},
		"page":{"type":"object","required":["total","limit","has_more","next_cursor"],"additionalProperties":false,
			"properties":{"total":{"type":"integer","minimum":0},"limit":{"type":"integer","minimum":1,"maximum":200},
				"has_more":{"type":"boolean"},"next_cursor":{"type":"string"}}}
	}
}`

const loopExecutionResultOutputSchema = `{
	"type":"object","required":["offset","next_offset","eof","total_bytes"],"additionalProperties":false,
	"properties":{
		"data_base64":{"type":"string","contentEncoding":"base64"},
		"text":{"type":"string"},
		"offset":{"type":"integer","minimum":0},"next_offset":{"type":"integer","minimum":0},
		"eof":{"type":"boolean"},"total_bytes":{"type":"integer","minimum":0}
	}
}`

const loopBulkQuarantineOutputSchema = `{
	"type":"object","required":["results","succeeded","skipped","failed"],"additionalProperties":false,
	"properties":{
		"action":{"type":"string"},
		"reason":{"type":"string"},
		"results":{"type":"array","items":{
			"type":"object","required":["node_id","item_index","outcome"],"additionalProperties":false,
			"properties":{
				"workspace_id":{"type":"string"},
				"run_id":{"type":"string"},
				"node_id":{"type":"string","minLength":1},
				"item_index":{"type":"integer","minimum":0},
				"outcome":{"type":"string","minLength":1},
				"code":{"type":"string"},
				"message":{"type":"string"}
			}
		}},
		"succeeded":{"type":"integer","minimum":0},
		"skipped":{"type":"integer","minimum":0},
		"failed":{"type":"integer","minimum":0}
	}
}`
