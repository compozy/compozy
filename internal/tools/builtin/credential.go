package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

//nolint:gosec // JSON schema of a public tool, without a value.
const credentialRequestSchema = `{
 "type":"object","required":["credentials","purpose"],"additionalProperties":false,
 "not":{"required":["command","terminal_id"]},
 "properties":{
 "credentials":{"type":"array","minItems":1,"maxItems":8,"items":{
 "type":"object","required":["ref"],"additionalProperties":false,
 "oneOf":[{"required":["env"]},{"required":["stdin"]},{"required":["prompt"]}],
 "properties":{"ref":{"type":"string","minLength":1},"env":{"type":"string","minLength":1},
 "stdin":{"const":true},"prompt":{"const":true}}}},
 "purpose":{"type":"string","minLength":1},"duration":{"type":"string","minLength":1,
 "description":"Suggested duration, such as 4h. The operator selects the scope."},
 "command":{"type":"string","minLength":1},"args":{"type":"array","items":{"type":"string"}},
 "cwd":{"type":"string"},"worktree":{"type":"string","minLength":1},
 "env":{"type":"object","additionalProperties":{"type":"string"}},
 "visible":{"type":"boolean"},"terminal_id":{"type":"string","minLength":1}
 }}`

func credentialDescriptors() []toolspkg.Descriptor {
	set := []toolspkg.ToolsetID{toolspkg.ToolsetIDCredentials}
	tags := []string{"credential", "1password"}
	hints := []string{"password", "one-time code", "hidden prompt"}
	return []toolspkg.Descriptor{
		nativeDescriptor(
			toolspkg.ToolIDCredentialList,
			"credential_list",
			"Credential List",
			"List 1Password items in this profile. Supply an item reference to list its fields. This tool never returns values.",
			`{"type":"object","additionalProperties":false,"properties":{"item":{"type":"string","minLength":1}}}`,
			toolspkg.RiskRead,
			true,
			false,
			false,
			set,
			tags,
			hints,
		),
		nativeDescriptor(toolspkg.ToolIDCredentialRequest, "credential_request", "Credential Request",
			"Request approval for one command or a hidden prompt. Bind each ref to env, stdin or prompt. "+
				"If pending, end your turn when other work ends. CompozyOS wakes this session. Do not poll.",
			credentialRequestSchema, toolspkg.RiskMutating, false, false, false, set, tags, hints),
		nativeDescriptor(
			toolspkg.ToolIDCredentialStatus,
			"credential_status",
			"Credential Status",
			"Read one request or list pending requests and active grants for this session. This tool never requests approval.",
			`{"type":"object","additionalProperties":false,"properties":{"request_id":{"type":"string","minLength":1}}}`,
			toolspkg.RiskRead,
			true,
			false,
			false,
			set,
			tags,
			hints,
		),
		nativeDescriptor(
			toolspkg.ToolIDCredentialCancel,
			"credential_cancel",
			"Credential Cancel",
			"Cancel a pending credential request from this session.",
			`{"type":"object","required":["request_id"],"additionalProperties":false,"properties":{"request_id":{"type":"string","minLength":1}}}`,
			toolspkg.RiskMutating,
			false,
			false,
			false,
			set,
			tags,
			hints,
		),
	}
}
