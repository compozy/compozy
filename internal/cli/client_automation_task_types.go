package cli

import (
	"github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
)

// AutomationJobQuery captures CLI filters for automation job list calls.
type AutomationJobQuery = automationpkg.JobListQuery

// AutomationJobListRecord is one structured automation job page.
type AutomationJobListRecord = contract.JobsResponse

// AutomationTriggerQuery captures CLI filters for automation trigger list calls.
type AutomationTriggerQuery = automationpkg.TriggerListQuery

// AutomationTriggerListRecord is one structured automation trigger page.
type AutomationTriggerListRecord = contract.TriggersResponse

// AutomationRunQuery captures CLI filters for automation run history calls.
type AutomationRunQuery = automationpkg.RunQuery

// AutomationJobCreateRequest captures the shared automation job create payload.
type AutomationJobCreateRequest = contract.CreateJobRequest

// AutomationJobUpdateRequest captures mutable automation job fields.
type AutomationJobUpdateRequest = contract.UpdateJobRequest

// AutomationTriggerCreateRequest captures the shared automation trigger create payload.
type AutomationTriggerCreateRequest = contract.CreateTriggerRequest

// AutomationTriggerUpdateRequest captures mutable automation trigger fields.
type AutomationTriggerUpdateRequest = contract.UpdateTriggerRequest

// JobRecord is the shared automation job payload.
type JobRecord = contract.JobPayload

// TriggerRecord is the shared automation trigger payload.
type TriggerRecord = contract.TriggerPayload

// RunRecord is the shared automation run payload.
type RunRecord = contract.RunPayload

// SchedulerStatusRecord is the shared scheduler status payload.
type SchedulerStatusRecord = contract.SchedulerStatusPayload

// SchedulerPauseRequest captures the shared scheduler pause payload.
type SchedulerPauseRequest = contract.SchedulerPauseRequest

// SchedulerResumeRequest captures the shared scheduler resume payload.
type SchedulerResumeRequest = contract.SchedulerResumeRequest

// SchedulerDrainRequest captures the shared scheduler drain payload.
type SchedulerDrainRequest = contract.SchedulerDrainRequest

// SchedulerDrainRecord is the shared scheduler drain response payload.
type SchedulerDrainRecord = contract.SchedulerDrainResponse

// AgentMeRecord is the shared agent caller identity payload.
type AgentMeRecord = contract.AgentMePayload

// AgentContextRecord is the shared bounded agent situation payload.
type AgentContextRecord = contract.AgentContextPayload

// AgentSpawnRequest captures one bounded child-session spawn request.
type AgentSpawnRequest = contract.AgentSpawnRequest

// AgentSpawnRecord is the stable child-session spawn response projection.
type AgentSpawnRecord = contract.AgentSpawnPayload

// SpawnPermissionPolicyRecord captures concrete spawn permission atoms.
type SpawnPermissionPolicyRecord = contract.SpawnPermissionPolicyPayload

// SpawnPermissionRequestRecord captures the requested spawn permission narrowing.
type SpawnPermissionRequestRecord = contract.SpawnPermissionRequestPayload
