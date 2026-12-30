package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

func operationDescriptors() []toolspkg.Descriptor {
	sets := []toolspkg.ToolsetID{toolspkg.ToolsetIDAuthoredContext}
	tags := []string{descriptorKeywordAgents, descriptorKeywordInstances}
	return []toolspkg.Descriptor{
		nativeDescriptor(
			toolspkg.ToolIDOperationList,
			"operation_list",
			"List external actions",
			"List external actions for an agent instance. Use state uncertain to find actions that need verification.",
			`{"type":"object","properties":{`+followUpTarget+`,"state":{"enum":["prepared","sent","confirmed","failed","uncertain","resolved"]}},"additionalProperties":false}`,
			toolspkg.RiskRead,
			true,
			false,
			false,
			sets,
			tags,
			[]string{"operation", "uncertain"},
		),
		nativeDescriptor(
			toolspkg.ToolIDOperationResolve,
			"operation_resolve",
			"Resolve an external action",
			"Confirm a sent action after a matching read from the same account. Ask the operator if no read proves the result.",
			`{"type":"object","required":["operation_id","sent"],"properties":{`+followUpTarget+`,"operation_id":{"type":"string","minLength":1},"sent":{"type":"boolean"}},"additionalProperties":false}`,
			toolspkg.RiskMutating,
			false,
			false,
			false,
			sets,
			tags,
			[]string{"operation", "resolve"},
		),
	}
}
