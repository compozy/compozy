package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

const (
	computerTag     = "computer"
	remoteAccessTag = "remote access"
)

var singleResultRemoteHost = map[toolspkg.ToolID]SingleResultReason{
	toolspkg.ToolIDDaemonRestartImpact: SingleResultContent,
	toolspkg.ToolIDDaemonRestarts:      SingleResultContent,
	toolspkg.ToolIDRemoteStatus:        SingleResultMinimal,
	toolspkg.ToolIDRemotePushTest:      SingleResultMinimal,
	toolspkg.ToolIDComputerSetupCancel: SingleResultMinimal,
	toolspkg.ToolIDComputerSetupAnswer: SingleResultMinimal,
	toolspkg.ToolIDComputerSetupStatus: SingleResultMinimal,
	toolspkg.ToolIDComputerList:        SingleResultMinimal,
	toolspkg.ToolIDComputerStatus:      SingleResultMinimal,
	toolspkg.ToolIDComputerAdd:         SingleResultMinimal,
	toolspkg.ToolIDComputerRemove:      SingleResultMinimal,
	toolspkg.ToolIDComputerRename:      SingleResultMinimal,
	toolspkg.ToolIDAccountStatus:       SingleResultMinimal,
	toolspkg.ToolIDAccountDeviceList:   SingleResultMinimal,
	toolspkg.ToolIDAccountDeviceRename: SingleResultMinimal,
}

func remoteHostDescriptors() []toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		toolspkg.ToolIDRemoteStatus,
		"remote_status",
		"Remote status",
		"Read remote access and hosted-route readiness for this computer.",
		`{"type":"object","additionalProperties":false}`,
		toolspkg.RiskRead,
		true,
		false,
		false,
		nil,
		[]string{remoteAccessTag, computerTag, "listeners"},
		[]string{"remote status", "is remote access enabled"},
	)
	descriptor.OutputSchema = []byte(remoteStatusOutput)
	cancel := nativeDescriptor(
		toolspkg.ToolIDComputerSetupCancel,
		"computer_setup_cancel",
		"Cancel computer setup",
		"Stop an unlinked SSH setup on this controller and release its slot.",
		`{"type":"object","additionalProperties":false,"required":["setup_id"],"properties":{"setup_id":{"type":"string","minLength":1}}}`,
		toolspkg.RiskDestructive,
		false,
		true,
		false,
		nil,
		[]string{"ssh", computerTag, "setup"},
		[]string{"cancel ssh computer setup", "release free computer slot"},
	)
	cancel.OutputSchema = []byte(`{"type":"object","additionalProperties":false,"required":["setup_id","state"],
		"properties":{"setup_id":{"type":"string"},"state":{"const":"cancelled"}}}`) //nolint:misspell // Public state.
	return append(
		[]toolspkg.Descriptor{descriptor, remotePushTestDescriptor(), cancel},
		controllerComputerDescriptors()...,
	)
}

func remotePushTestDescriptor() toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		toolspkg.ToolIDRemotePushTest,
		"remote_push_test",
		"Send test notification",
		"Send a test notification from this computer to the phones of the account. "+
			"Wait up to 10 seconds for the push service result of each phone.",
		`{"type":"object","additionalProperties":false,"properties":{
			"device_id":{"type":"string","minLength":1,
				"description":"Phone that receives the test. Omit it to notify every eligible phone."}}}`,
		toolspkg.RiskOpenWorld,
		false,
		false,
		true,
		nil,
		[]string{remoteAccessTag, "phone", "notification", "push"},
		[]string{"test phone notification", "check push delivery"},
	)
	descriptor.OutputSchema = []byte(remotePushTestOutput)
	return descriptor
}

const remotePushTestOutput = `{
	"type":"object","additionalProperties":false,"required":["event_id","results"],
	"properties":{
		"event_id":{"type":"string"},
		"results":{"type":"array","items":{
			"type":"object","additionalProperties":false,"required":["device_id","stage"],
			"properties":{
				"device_id":{"type":"string"},
				"name":{"type":"string"},
				"stage":{"type":"string","enum":["queued","provider_accepted","provider_rejected","dropped"]},
				"reason":{"type":"string"},
				"provider_code":{"type":"string"},
				"platform":{"type":"string"},
				"preview":{"type":"string","enum":["encrypted","generic"]},
				"preview_reason":{"type":"string","enum":["no_attestation","preview_none"]}
			}}}
	}
}`

const remoteStatusOutput = `{
	"type":"object","additionalProperties":false,
	"required":["computer_id","name","enabled","listener","direct","cloud_route",
		"entitlement","control_link","require_device_approval"],
	"properties":{
		"computer_id":{"type":"string"},
		"name":{"type":"string"},
		"enabled":{"type":"boolean"},
		"diagnosis":{"type":"object","required":["code","message"],"additionalProperties":false,
			"properties":{"code":{"type":"string"},"message":{"type":"string"}}},
		"listener":{"type":"string"},
		"direct":{"type":"object","required":["enabled"],"additionalProperties":false,
			"properties":{"enabled":{"type":"boolean"},"addresses":{"type":"array","items":{"type":"string"}}}},
		"cloud_route":{"type":"object","required":["enabled","state","hostname"],"additionalProperties":false,
			"properties":{
				"enabled":{"type":"boolean"},
				"state":{"type":"string"},
				"hostname":{"type":["string","null"]},
				"diagnosis":{"type":"string"},
				"diagnosis_code":{"type":"string"}
			}},
		"entitlement":{"type":["object","null"],"required":["valid_until","plan"],"additionalProperties":false,
			"properties":{"valid_until":{"type":"string","format":"date-time"},"plan":{"type":"string"}}},
		"control_link":{"type":"string"},
		"require_device_approval":{"type":"boolean"},
		"push":{"type":"object","additionalProperties":false,
			"required":["enabled","preview","recipients","unattested","backlog","last_event_at","last_error"],
			"properties":{
				"enabled":{"type":"boolean"},
				"preview":{"type":"string","enum":["full","title","none"]},
				"recipients":{"type":"integer"},
				"unattested":{"type":"integer"},
				"backlog":{"type":"integer"},
				"last_event_at":{"type":["string","null"],"format":"date-time"},
				"last_error":{"type":["object","null"],"required":["code","message","at"],"additionalProperties":false,
					"properties":{"code":{"type":"string"},"message":{"type":"string"},
						"at":{"type":"string","format":"date-time"}}},
				"last_stage":{"type":"string"},
				"last_platform":{"type":"string"}
			}}
	}
}`
