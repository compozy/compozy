package swarm

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	panelSpanMention       = "mention"
	panelSpanTab           = "tab"
	panelSpanSession       = "session"
	panelToneNeutral       = "neutral"
	panelToneDestructive   = "destructive"
	panelLabelFinished     = "Finished"
	panelCollectionPrepend = "prepend"
	panelText              = "text"
)

func readOnlyPanelText(locale panelLanguage) string {
	return locale.Text(
		readOnlySwarmNotice,
		"Os dados do Swarm estão em modo somente leitura após uma falha de integridade. "+
			"Interrompa os membros ativos e siga as instruções de recuperação do banco de dados do Swarm.",
	)
}

func panelHeader(r statusResult, count int, history []contracts.PanelFilter) contracts.PanelBlock {
	header := contracts.PanelBlock{
		ID: r.SwarmID, Title: r.Title, Subtitle: firstNonempty(r.ObjectiveLine, r.Objective), Filters: history,
		State: panelSwarmState(r),
		Metrics: []contracts.PanelMetric{
			panelMetric(
				r.locale.Text("Needs you", "Requer sua atenção"),
				count,
			),
			panelMetric(r.locale.Text("Working", "Em atividade"), r.Counts.Working),
			panelMetric(
				r.locale.Text("Standing by", "Em espera"),
				r.Counts.StandingBy,
			),
			panelMetric(r.locale.Text(panelLabelFinished, "Concluído"), r.Assignments.Finished),
		},
	}
	activity := r.lastMessageAt
	for _, member := range r.Members {
		if panelTime(member.lastTurnAt).After(panelTime(activity)) {
			activity = member.lastTurnAt
		}
	}
	header.Blocks = []contracts.PanelBlock{panelUsage(r), panel.Text(contracts.PanelBlock{
		Spans: []contracts.PanelSpan{
			{Type: panelText, Text: r.locale.Text("Last activity ", "Última atividade ")},
			{Type: "time", Text: firstNonempty(activity, r.createdAt)},
		},
	})}
	if issues := r.Wakes.Lost + r.Wakes.Refused; issues > 0 {
		header.Blocks = append(header.Blocks, panel.Text(contracts.PanelBlock{
			ID: "wake-delivery",
			Spans: []contracts.PanelSpan{
				{Type: panelSpanTab, ID: "messages", Text: wakeDeliveryLabel(issues, r.locale)},
			},
			Hint: fmt.Sprintf(
				r.locale.Text(
					"%d unconfirmed · %d refused. Messages remain in the feed.",
					"%d sem confirmação · %d recusadas. As mensagens continuam no feed.",
				),
				r.Wakes.Lost,
				r.Wakes.Refused,
			),
		}))
	}
	if r.State == stateFinished {
		header.Metrics = append(
			header.Metrics,
			panelMetric(r.locale.Text("Assignments", "Atribuições"), r.Assignments.Total),
		)
		header.Subtitle = firstNonempty(r.finalSummary, header.Subtitle)
		return panel.Header(header)
	}
	withPanelControls(&header, r)
	return panel.Header(header)
}

func panelSwarmState(r statusResult) *contracts.PanelState {
	switch {
	case r.ReadOnly:
		return &contracts.PanelState{Word: r.locale.Text("Read-only", "Somente leitura"), Tone: panelToneAttention}
	case r.State == stateFinished:
		return &contracts.PanelState{Word: r.locale.Text(panelLabelFinished, "Concluído"), Tone: "success"}
	case r.State == statePaused:
		word := r.locale.Text("Paused", "Pausado")
		switch r.PauseCause {
		case spendLimitCause:
			word = r.locale.Text("Paused · Spend limit reached", "Pausado · Limite de gastos atingido")
		case pauseOperatorStopped:
			word = r.locale.Text("Paused · Lead stopped", "Pausado · Líder interrompido")
		case leadArchivedCause:
			word = r.locale.Text("Paused · Lead archived", "Pausado · Líder arquivado")
		case leadUnavailableCause:
			word = r.locale.Text("Paused · Lead unavailable", "Pausado · Líder indisponível")
		case "finish":
			word = r.locale.Text("Finishing", "Concluindo")
		}
		return &contracts.PanelState{Word: word, Tone: "idle"}
	case r.Stalled:
		return &contracts.PanelState{Word: r.locale.Text("Stalled", "Sem progresso"), Tone: panelToneAttention}
	default:
		return &contracts.PanelState{Word: r.locale.Text("Working", "Em atividade"), Tone: panelToneNeutral}
	}
}

func panelUsage(r statusResult) contracts.PanelBlock {
	tokens := panel.FormatCount(string(r.locale), r.Usage.TotalTokens)
	label := tokens + " tokens"
	if r.Limits.SpendTokens != nil {
		label = fmt.Sprintf(
			r.locale.Text("%s of %s tokens", "%s de %s tokens"),
			tokens,
			panel.FormatCount(string(r.locale), *r.Limits.SpendTokens),
		)
	}
	if r.Usage.costCurrency != "" {
		label += " · " + r.Usage.costCurrency + " " + panel.FormatCost(string(r.locale), r.Usage.cost)
		if r.Usage.costEstimate {
			label += r.locale.Text(" estimated", " (estimativa)")
		}
	}
	if !r.Usage.Complete {
		label += r.locale.Text(" · Partial", " · Parcial")
	}
	if r.Limits.SpendTokens == nil {
		return panel.Text(contracts.PanelBlock{Text: label})
	}
	used := min(r.Usage.TotalTokens, *r.Limits.SpendTokens)
	return panel.Progress(contracts.PanelBlock{
		Label: label,
		Total: float64(*r.Limits.SpendTokens),
		Segments: []contracts.PanelSegment{
			{Value: float64(used), Tone: panelToneNeutral, Label: r.locale.Text("Used", "Usado")},
		},
	})
}

func panelMetric(label string, value any) contracts.PanelMetric {
	return contracts.PanelMetric{Label: label, Value: panelJSON(value)}
}

func panelJSON(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		slog.Error("Could not encode swarm panel value", "error", err)
		return nil
	}
	return raw
}

func panelTime(value string) time.Time {
	at, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}
	}
	return at
}

func wakeDeliveryLabel(count int, locale panelLanguage) string {
	if count == 1 {
		return locale.Text("1 wake issue", "1 falha de ativação")
	}
	return strconv.Itoa(count) + locale.Text(" wake issues", " falhas de ativação")
}

func withPanelControls(header *contracts.PanelBlock, r statusResult) {
	if r.ReadOnly {
		header.Subtitle = readOnlyPanelText(r.locale)
		if r.SwarmID != "" && r.State != stateFinished {
			header.Menu = []contracts.PanelAction{stopPanelAction(r)}
		}
		return
	}
	if r.finalSummary != "" {
		stop := stopPanelAction(r)
		stop.Label = r.locale.Text("Stop sessions", "Interromper sessões")
		header.Menu = []contracts.PanelAction{stop}
		return
	}
	toggle := "pause"
	label := r.locale.Text("Pause swarm", "Pausar swarm")
	if r.State == statePaused {
		toggle, label = "resume", r.locale.Text("Resume swarm", "Retomar swarm")
	}
	if r.PauseCause != spendLimitCause || r.Limits.SpendTokens == nil ||
		r.Usage.TotalTokens < *r.Limits.SpendTokens {
		header.Actions = []contracts.PanelAction{swarmAction(r, toggle, label)}
	}
	header.Menu = []contracts.PanelAction{stopPanelAction(r)}
	header.Blocks = append(header.Blocks, finishPanelForm(r), limitsPanelForm(r))
}

func swarmAction(r statusResult, tool, label string) contracts.PanelAction {
	return contracts.PanelAction{
		ID: r.SwarmID + "-" + tool, Label: label, Tool: "ext__swarm__" + tool,
		Input: map[string]json.RawMessage{"swarm_id": panelJSON(r.SwarmID)},
	}
}

func stopPanelAction(r statusResult) contracts.PanelAction {
	action := swarmAction(r, "stop", r.locale.Text("Stop swarm", "Interromper swarm"))
	action.Confirm = &contracts.PanelConfirmation{
		Title: r.locale.Text(
			"Stop the swarm?",
			"Interromper o swarm?",
		),
		Body: r.locale.Text(
			"Every member stops now. The swarm pauses. You can resume it.",
			"Todos os membros param agora. O swarm fica pausado. Você pode retomá-lo.",
		),
		ActionLabel: action.Label,
	}
	return action
}

func finishPanelForm(r statusResult) contracts.PanelBlock {
	action := swarmAction(r, "finish", r.locale.Text("Finish swarm", "Concluir swarm"))
	action.Tone = panelToneDestructive
	action.Fields = []string{fieldSummary}
	action.Confirm = &contracts.PanelConfirmation{
		Title: r.locale.Text("Finish the swarm?", "Concluir o swarm?"),
		Body: r.locale.Text(
			"Every member is retired. Messages and captures stay readable. ",
			"Todos os membros saem. As mensagens e capturas continuam disponíveis. ",
		) +
			r.locale.Text(
				"Work that is not landed stays in its working copy.",
				"O trabalho ainda não integrado permanece na cópia de trabalho.",
			),
		ActionLabel: action.Label,
	}
	return panel.Form(contracts.PanelBlock{
		ID:     action.ID,
		Title:  action.Label,
		Tone:   action.Tone,
		Submit: &contracts.PanelSubmit{Action: action},
		Fields: []contracts.PanelField{
			{ID: fieldSummary, Label: r.locale.Text("Final summary", "Resumo final"), Type: panelText, Required: true},
		},
	})
}

func limitsPanelForm(r statusResult) contracts.PanelBlock {
	action := swarmAction(r, "limits", r.locale.Text("Save limits", "Salvar limites"))
	action.Fields = []string{"live_members", fieldSpendTokens, "helpers"}
	fields := []contracts.PanelField{
		{
			ID:      "live_members",
			Label:   r.locale.Text("Live members (1–64)", "Membros ativos (1–64)"),
			Type:    "number",
			Default: panelJSON(r.Limits.LiveMembers),
		},
		{
			ID:    fieldSpendTokens,
			Label: r.locale.Text("Spend limit (tokens)", "Limite de gastos (tokens)"),
			Type:  "number",
		},
		{
			ID:      "helpers",
			Label:   r.locale.Text("Allow members to add helpers", "Permitir que membros adicionem ajudantes"),
			Type:    "toggle",
			Default: panelJSON(r.Limits.Helpers),
		},
	}
	block := contracts.PanelBlock{
		ID:     action.ID,
		Title:  r.locale.Text("Limits", "Limites"),
		Submit: &contracts.PanelSubmit{Action: action},
		Fields: fields,
	}
	if r.Limits.SpendTokens != nil {
		block.Fields[1].Default = panelJSON(*r.Limits.SpendTokens)
		removeLimit := swarmAction(r, "limits", r.locale.Text("Remove spend limit", "Remover limite de gastos"))
		removeLimit.ID += "-remove-spend"
		removeLimit.Input[fieldSpendTokens] = panelJSON(nil)
		block.Blocks = []contracts.PanelBlock{panel.Action(contracts.PanelBlock{Action: &removeLimit})}
	}
	return panel.Form(block)
}
