package builtin

import (
	"strings"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

func controllerComputerDescriptors() []toolspkg.Descriptor {
	return append([]toolspkg.Descriptor{
		controllerComputerDescriptor(
			toolspkg.ToolIDComputerList,
			"List computers",
			"List linked computers and local execution settings. On supported tools, set computer to a linked name or ID. "+
				"Omit computer for local calls. For computer_not_found, select a listed name. "+
				"For computer_not_added, use compozy__computer_add with operator authorization. "+
				"For computer_update_required, ask the operator to update the destination.",
			emptyInputSchema,
			computerListOutput,
			toolspkg.RiskRead,
		),
		controllerComputerDescriptor(
			toolspkg.ToolIDComputerStatus,
			"Inspect a computer",
			"Read a computer's routes, scopes and current connection status.",
			`{"type":"object","additionalProperties":false,"required":["id"],"properties":{"id":{"type":"string","minLength":1}}}`,
			computerStatusOutput,
			toolspkg.RiskRead,
		),
		controllerComputerDescriptor(
			toolspkg.ToolIDComputerAdd,
			"Add a computer",
			"Start an SSH setup or add a computer already linked to the account.",
			computerAddInput,
			`{"oneOf":[`+computerStatusOutput+`,`+computerSetupOutput+`]}`,
			toolspkg.RiskOpenWorld,
		),
		controllerComputerDescriptor(
			toolspkg.ToolIDComputerRemove,
			"Remove a computer",
			"Remove a computer from this controller and optionally unlink it from the account.",
			`{"type":"object","additionalProperties":false,"required":["id"],"properties":{"id":{"type":"string","minLength":1},"unlink":{"type":"boolean"}}}`,
			`{"type":"object","additionalProperties":false,"required":["removed"],"properties":{"removed":{"type":"boolean"}}}`,
			toolspkg.RiskDestructive,
		),
		controllerComputerDescriptor(
			toolspkg.ToolIDComputerRename,
			"Rename a computer",
			"Rename an added computer, or this computer with id local, on the account. The hosted address stays the same.",
			renameInput,
			`{"type":"object","additionalProperties":false,"required":["id","name","local"],"properties":{"id":{"type":"string"},"name":{"type":"string"},"local":{"type":"boolean"}}}`,
			toolspkg.RiskOpenWorld,
		),
		controllerComputerDescriptor(
			toolspkg.ToolIDComputerSetupStatus,
			"Read computer setup",
			"Read SSH setup progress or wait for a change for up to 30 seconds.",
			`{"type":"object","additionalProperties":false,"required":["setup_id"],"properties":{"setup_id":{"type":"string","minLength":1},"wait_ms":{"type":"integer","minimum":0,"maximum":30000}}}`,
			computerSetupOutput,
			toolspkg.RiskRead,
		),
		controllerComputerDescriptor(
			toolspkg.ToolIDComputerSetupAnswer,
			"Answer SSH host trust",
			"Accept or reject the SSH host key shown by computer setup. The operator enters secrets in the app or CLI.",
			`{"type":"object","additionalProperties":false,"required":["setup_id","accept"],"properties":{"setup_id":{"type":"string","minLength":1},"accept":{"type":"boolean"}}}`,
			emptyInputSchema,
			toolspkg.RiskOpenWorld,
		),
		controllerComputerDescriptor(
			toolspkg.ToolIDAccountStatus,
			"Read account status",
			"Read the local sign-in state, linked device, account token name, and plan.",
			emptyInputSchema,
			accountStatusOutput,
			toolspkg.RiskRead,
		),
	}, accountDeviceDescriptors()...)
}

// accountDeviceDescriptors lists the controller-only account device tools.
func accountDeviceDescriptors() []toolspkg.Descriptor {
	return []toolspkg.Descriptor{
		controllerComputerDescriptor(
			toolspkg.ToolIDAccountDeviceList,
			"List account devices",
			"List the devices signed in to the account, marking this device.",
			emptyInputSchema,
			`{"type":"object","additionalProperties":false,"required":["devices"],"properties":{"devices":{"type":"array","items":`+accountDeviceOutput+`}}}`,
			toolspkg.RiskRead,
		),
		controllerComputerDescriptor(
			toolspkg.ToolIDAccountDeviceRename,
			"Rename an account device",
			"Rename a device on the account. Members can rename only this device; admins can rename any device.",
			renameInput,
			accountDeviceOutput,
			toolspkg.RiskOpenWorld,
		),
	}
}

func controllerComputerDescriptor(
	id toolspkg.ToolID,
	title, description, input, output string,
	risk toolspkg.RiskClass,
) toolspkg.Descriptor {
	descriptor := nativeDescriptor(id, strings.TrimPrefix(id.String(), "compozy__"), title, description, input, risk,
		risk == toolspkg.RiskRead, risk == toolspkg.RiskDestructive, risk == toolspkg.RiskOpenWorld,
		nil, []string{computerTag, remoteAccessTag}, []string{title})
	descriptor.OutputSchema = []byte(output)
	return descriptor
}

const computerAddInput = `{"type":"object","additionalProperties":false,"required":["kind"],"properties":{
	"kind":{"type":"string","enum":["ssh","account"]},
	"id":{"type":"string","minLength":1,"description":"Required when kind is account."},
	"host":{"type":"string","minLength":1,"description":"Required when kind is ssh."},
	"user":{"type":"string"},"port":{"type":"integer","minimum":1,"maximum":65535},"name":{"type":"string"},
	"trust_host_fingerprint":{"type":"string"}}}`

const renameInput = `{"type":"object","additionalProperties":false,"required":["id","name"],"properties":{
	"id":{"type":"string","minLength":1},"name":{"type":"string","minLength":1,"maxLength":128}}}`

const accountDeviceOutput = `{"type":"object","required":["id","name","kind","admin","last_seen_at","this_device"],
	"properties":{"id":{"type":"string"},"name":{"type":"string"},"kind":{"type":"string"},"admin":{"type":"boolean"},
	"last_seen_at":{"type":"string","format":"date-time"},"this_device":{"type":"boolean"}}}`

const computerIdentityProperties = `"id":{"type":"string"},"name":{"type":"string"},
	"platform":{"type":"string"},"version":{"type":"string"},"device_kind":{"type":"string"},"model":{"type":"string"}`

const computerListOutput = `{"type":"object","required":["computers","local"],"properties":{
	"computers":{"type":"array","items":` + computerStatusOutput + `},
	"local":{"type":"object","required":["run_agents","distribute_subagents","load_balancing","load_balancing_weight"],
	"properties":{` + computerIdentityProperties + `,"run_agents":{"type":"boolean"},
	"distribute_subagents":{"type":"boolean"},
	"load_balancing":{"type":"boolean"},"load_balancing_weight":{"type":"integer"}}}}}`

const computerStatusOutput = `{"type":"object",
	"required":["id","name","status","enabled","load_balancing_weight","routes","scopes"],
	"properties":{` + computerIdentityProperties + `,"status":{"type":"string"},"enabled":{"type":"boolean"},
	"load_balancing_weight":{"type":"integer"},"routes":{"type":"array","items":{"type":"object"}},
	"scopes":{"type":["array","null"],"items":{"type":"string"}}}}`

const computerSetupOutput = `{"type":"object","required":["setup_id","step","state","prompt","error","computer_id"],
	"properties":{"setup_id":{"type":"string"},"step":{"type":"string"},"state":{"type":"string"},
	"prompt":{"type":["object","null"]},"prompt_kind":{"type":"string"},"error":{"type":["object","null"]},
	"computer_id":{"type":["string","null"]}}}`

const accountStatusOutput = `{"type":"object",
	"required":["remote_computers_used","remote_computers_limit","cloud_routes_used","cloud_routes_limit","device"],
	"properties":{
	"state":{"type":"string"},"plan":{"type":"string"},"email":{"type":"string"},"token_name":{"type":"string"},
	"remote_computers_used":{"type":"integer"},"remote_computers_limit":{"type":["integer","null"]},
	"cloud_routes_used":{"type":"integer"},"cloud_routes_limit":{"type":"integer"},
	"device":{"type":["object","null"]}}}`
