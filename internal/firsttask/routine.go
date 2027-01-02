package firsttask

import (
	"context"
	"strings"

	"github.com/compozy/compozy/internal/automation/model"
)

type Suggestions interface {
	CreateSuggestion(context.Context, *model.Suggestion, int) (model.Suggestion, error)
}

func (s *Service) Routine(
	ctx context.Context, profile, workspace, id, agent, locale string, pendingCap int,
) (model.Suggestion, error) {
	run, err := s.Store.Get(ctx, profile, workspace, id)
	if err != nil {
		return model.Suggestion{}, err
	}
	task, ok := lookup(run.TaskID)
	if !ok || run.State != "done" || strings.TrimSpace(run.Result) == "" {
		return model.Suggestion{}, ErrInvalid
	}
	if s.suggestions == nil || pendingCap <= 0 {
		return model.Suggestion{}, ErrUnavailable
	}
	key := "first-task:v1:" + run.TaskID
	digest := model.ConfigIDDigest(profile, workspace, key)
	title := localized(locale, task.title, task.pt)
	jobScope := model.AutomationScopeWorkspace
	if workspace == "" {
		jobScope = model.AutomationScopeGlobal
	}
	prompt := "Review the tracked project files. " + task.prompt
	if task.goal != goalProject {
		prompt = "Ask me for the current text. " + task.prompt
	}
	if locale == "pt-BR" {
		prompt = "Revise os arquivos rastreados do projeto. " + task.pt + "."
		if task.goal != goalProject {
			prompt = "Peça o texto atual. " + task.pt + "."
		}
	}
	return s.suggestions.CreateSuggestion(ctx, &model.Suggestion{
		ID: "sugcat_" + digest, ProfileID: profile, WorkspaceID: workspace, Source: model.SuggestionSourceCatalog,
		Status: model.SuggestionStatusPending, DedupKey: key, PersonOnly: true,
		Payload: model.Job{
			ID: "jobsug_" + digest, ProfileID: profile, WorkspaceID: workspace, Scope: jobScope,
			Name: title, TargetKind: model.TargetKindAgent, AgentName: agent, Prompt: prompt,
			Schedule: &model.ScheduleSpec{
				Mode: model.ScheduleModeCron, Expr: "0 9 * * 1", CatchUpPolicy: model.SchedulerCatchUpPolicyRunOnce,
			},
			Enabled: true, Retry: model.DefaultRetryConfig(), FireLimit: model.DefaultFireLimitConfig(),
			FailureLimit: model.DefaultFailureLimit(), Source: model.JobSourceDynamic,
		},
	}, pendingCap)
}
