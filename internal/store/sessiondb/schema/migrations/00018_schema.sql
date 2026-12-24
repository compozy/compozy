-- +goose Up
-- create index "idx_events_tool_call" to table: "events"
CREATE INDEX idx_events_tool_call
		ON events(
			transcript_entry_key,
			COALESCE(
				CASE WHEN json_valid(content) THEN COALESCE(
					NULLIF(trim(content ->> '$.tool_call_id'), ''),
					NULLIF(trim(content ->> '$.toolCallId'), '')
				) END,
				turn_id || ':' || id
			),
			type,
			sequence
		) WHERE type IN ('tool_call', 'tool_result') AND archived = 0;
