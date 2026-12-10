package main

import (
	"path/filepath"
	"runtime"
	"slices"
)

const (
	stepCommand     = "command_exec"
	pixTraffic      = "traffic"
	pixLedger       = "ledger"
	pixMobile       = "mobile"
	pixRisk         = "risk"
	pixReplayMember = "replay"
	pixRelease      = "release"
	pixNote         = "note"

	swarmRequestID    = "request_id"
	pixObjective      = "Investigate the Brazil Pix incident and decide whether to reopen the canary."
	pixReplay         = "Run the isolated replay."
	pixApprove        = "Authorize Costa at 5%."
	pixHold           = "Hold both routes."
	pixSession        = "Brazil Pix incident · canary decision"
	pixRouteSeries    = "Route health"
	pixCheckoutSeries = "Mobile checkout"
	pixPayments       = "settlement"
	pixOps            = "operations"
	pixUX             = "experience"
	trafficBrief      = "Compare the Serra and Costa timeout windows and identify the route to isolate."
	ledgerBrief       = "Match the three repeated callbacks to bank receipts and quantify the journal drift."
	mobileBrief       = "Compare the Pix copy action on the original and revised mobile checkout."
	riskBrief         = "Define stop conditions for a route-isolated Pix canary and request a ledger check."
	replayBrief       = "Replay delayed and duplicate callbacks against the candidate idempotency key."
	releaseBrief      = "Review the isolated Costa windows and publish the 5% release gate."
)

func swarmStep(tool, id string, input map[string]any) map[string]any {
	return map[string]any{fieldKind: stepNativeTool, fieldToolID: "ext__swarm__" + tool,
		fieldToolCallID: id, fieldRawInput: input}
}

func pixTurn(name, match string, steps ...map[string]any) map[string]any {
	return map[string]any{
		fieldName:  name,
		fieldMatch: map[string]any{"raw_user_text_contains": match},
		fieldSteps: steps,
	}
}

type pixAssignment struct{ name, group, title, brief string }

var pixTriageTeam = []pixAssignment{
	{pixTraffic, pixOps, "Isolate the failing route", trafficBrief},
	{pixLedger, pixPayments, "Reconcile callback retries", ledgerBrief},
	{pixMobile, pixUX, "Review the checkout recovery path", mobileBrief},
	{pixRisk, pixOps, "Set the release stop conditions", riskBrief},
}

var pixRecoveryTeam = []pixAssignment{
	{pixReplayMember, pixPayments, "Prove callbacks are idempotent", replayBrief},
	{pixRelease, pixOps, "Evaluate the 5% rollout gate", releaseBrief},
}

func pixStaffedTurn(
	name, match string,
	before []map[string]any,
	team []pixAssignment,
	after ...map[string]any,
) map[string]any {
	steps := before
	for _, member := range team {
		steps = append(steps, pixMember(member.name, member.group, member.title, member.brief))
	}
	return pixTurn(name, match, append(steps, after...)...)
}

func pixMember(name, group, assignment, brief string) map[string]any {
	return swarmStep("add", "add-"+name, map[string]any{fieldName: name, "group": group,
		"assignment": assignment, "brief": brief, "workspace": "shared", fieldAgent: agentCheckout,
		swarmRequestID: "pix-add-" + name})
}

type pixImage struct {
	file, caption string
}

func pixCapture(file, series, caption string, related ...pixImage) map[string]any {
	images := append([]pixImage{{file, caption}}, related...)
	captures := make([]map[string]string, 0, len(images))
	for _, image := range images {
		captures = append(captures, map[string]string{
			"series": series, "caption": image.caption, "path": "captures/pix-" + image.file + ".png",
		})
	}
	return swarmStep("post", "post-"+file, map[string]any{
		fieldText: caption, swarmRequestID: "pix-" + file, "captures": captures,
	})
}

func pixPost(id, kind, message string) map[string]any {
	return swarmStep("post", id, map[string]any{fieldKind: kind, fieldText: message, swarmRequestID: id})
}

func pixRead(id string) map[string]any {
	return swarmStep("read", "read-"+id, map[string]any{})
}

func pixEvidence(file, title, contains string) map[string]any {
	command := "cat"
	args := []string{filepath.Join("evidence", file+".csv")}
	if runtime.GOOS == "windows" {
		command = "cmd.exe"
		args = append([]string{"/d", "/c", "type"}, args...)
	}
	return map[string]any{fieldKind: stepCommand, fieldToolCallID: "inspect-" + file, fieldTitle: title,
		fieldCommand: command, fieldArgs: args, fieldExpectExitCode: 0,
		"expect_output_contains": contains, fieldEmitOutput: true}
}

func pixDone(name, summary string) map[string]any {
	return swarmStep("done", "done-"+name, map[string]any{fieldSummary: summary, swarmRequestID: "pix-done-" + name})
}

func pixDecision(compozyPath, name, prompt, summary string) map[string]any {
	team := slices.Concat(pixTriageTeam, pixRecoveryTeam)
	args := []string{"evidence/decision-ready.mjs", compozyPath}
	for _, member := range team {
		args = append(args, member.name)
	}
	steps := []map[string]any{
		{
			fieldKind:           stepCommand,
			fieldToolCallID:     "verify-assignments",
			fieldTitle:          "Check outstanding Swarm assignments",
			fieldCommand:        "bun",
			fieldArgs:           args,
			fieldExpectExitCode: 0,
			fieldEmitOutput:     true,
		},
		pixRead(name),
		pixPost("decision-"+name, pixNote, summary),
	}
	for _, member := range team {
		steps = append(steps, swarmStep("retire", "retire-"+member.name, map[string]any{fieldName: member.name}))
	}
	steps = append(steps, swarmStep("finish", "finish-"+name, map[string]any{fieldSummary: summary}), textStep(summary))
	return map[string]any{
		fieldName:  "close-" + name,
		fieldMatch: map[string]string{fieldTurnSource: "user", "user_text": prompt},
		fieldSteps: steps,
	}
}

func pixSwarmTurns(compozyPath string) []map[string]any {
	turns := []map[string]any{
		pixStaffedTurn(
			"triage-pix",
			pixObjective, []map[string]any{
				swarmStep(
					"start",
					"start-pix",
					map[string]any{"objective": pixObjective, swarmRequestID: "pix-incident"},
				),
				swarmStep("plan", "plan-pix", map[string]any{
					fieldTitle: "Brazil Pix · incident review",
					"objective_line": "Trace the timeout spike, reconcile the journal, and decide whether Costa can reopen " +
						"at 5%.",
					"groups": []map[string]string{
						{fieldName: pixOps, fieldTitle: "Incident response"},
						{fieldName: pixPayments, fieldTitle: "Payment integrity"},
						{fieldName: pixUX, fieldTitle: "Checkout experience"},
					},
				}),
			}, pixTriageTeam,
			pixPost(
				"triage-order",
				pixNote,
				"@risk Collect the route and journal findings. Keep Serra out of the candidate replay.",
			),
			textStep(
				"Review the incident evidence in Swarm. Send “"+pixReplay+"” to bring in replay and release engineering.",
			),
		),
	}
	turns = append(turns, pixInvestigationTurns()...)
	turns = append(turns, pixRecoveryTurns()...)
	return append(
		turns,
		pixDecision(
			compozyPath,
			"approve",
			pixApprove,
			"Decision: authorize Costa at 5% for 30 minutes. Serra stays at 0%. Traffic watches "+
				"latency and timeouts. Ledger watches duplicate debits and drift. Halt intake on any "+
				"breach.",
		),
		pixDecision(
			compozyPath,
			"hold",
			pixHold,
			"Decision: hold both routes at 0%. Release owns the hold. Retain the replay and "+
				"reconciliation evidence for the next review.",
		),
		pixTurn(
			"read-swarm-feed",
			"Read them with ext__swarm__read.",
			pixRead("wake"),
			textStep("Reviewed the latest Swarm evidence."),
		),
	)
}

func pixInvestigationTurns() []map[string]any {
	return []map[string]any{
		pixTurn(
			"inspect-routes",
			trafficBrief,
			pixEvidence("route-windows", "Inspect five-minute route windows", "09:15,Serra,2000,96,2410"),
			pixCapture(
				"route-incident",
				pixRouteSeries,
				"09:15 BRT · Serra timed out on 96 of 2,000 intents (4.8%). Costa timed out on four "+
					"(0.2%).",
			),
			pixDone(pixTraffic, "Serra p95 rose to 2,410 ms. Keep its weight at zero. Costa stayed below the 1% stop "+
				"line in all four windows."),
		),
		pixTurn(
			"audit-ledger",
			ledgerBrief,
			pixEvidence("ledger-exceptions", "Match callback IDs to bank receipts", "PX-2831,219.90,1,2"),
			pixCapture(
				pixLedger,
				"Settlement reconciliation",
				"PX-2814, PX-2819 and PX-2831 each have one bank debit and two journal rows.",
			),
			pixPost(
				"ledger-block",
				"blocked",
				"@traffic Do not retry debits. Three duplicate journal entries account for R$422.40. "+
					"Reconcile before reopening.",
			),
			pixDone(pixLedger, "No customer was charged twice in this sample. Reverse the three shadow entries and "+
				"replay by payment intent."),
		),
		pixTurn(
			"inspect-mobile",
			mobileBrief,
			pixCapture(
				"baseline",
				pixCheckoutSeries,
				"At a narrow viewport, order details push the copy action below the total.",
				pixImage{
					"revised",
					"Keep the Pix reference and copy action together while a bank acknowledgement is pending.",
				},
			),
			pixDone(pixMobile, "The revised checkout keeps the same payment reference visible. A second copy reuses "+
				"the original intent."),
		),
		pixTurn(
			"record-risk",
			riskBrief,
			pixRead(pixRisk),
			pixPost(
				"risk-block",
				"blocked",
				"@ledger @traffic Before a canary: zero duplicate bank debits, zero journal drift, "+
					"timeout rate below 1%, p95 below 800 ms.",
			),
			map[string]any{
				fieldKind:       stepNativeTool,
				fieldToolID:     "compozy__clarify",
				fieldToolCallID: "witness-cohort",
				fieldRawInput: map[string]any{"question": "Which replay cohort needs a witnessed sign-off?",
					"choices": []string{"Late acknowledgement after retry", "Duplicate webhook delivery"}},
			},
			pixDone(pixRisk, "The operator recorded the witness cohort. Keep both retry cases in the replay and "+
				"retain the evidence for sign-off."),
		),
	}
}

func pixRecoveryTurns() []map[string]any {
	return []map[string]any{
		pixStaffedTurn(
			"open-replay",
			pixReplay, []map[string]any{
				pixRead("triage"),
				pixPost(
					"isolate",
					pixNote,
					"Replay scope: reconcile the three shadow entries, exclude Serra and route every window through Costa.",
				),
			}, pixRecoveryTeam,
			textStep(
				"Inspect the release gate in Progress. Reply “"+pixApprove+"” or “"+pixHold+"”",
			),
		),
		pixTurn(
			"run-replay",
			replayBrief,
			pixRead(pixReplayMember),
			map[string]any{
				fieldKind:                stepCommand,
				fieldToolCallID:          "execute-replay",
				fieldTitle:               "Replay 8,080 Pix callbacks",
				fieldCommand:             "bun",
				fieldArgs:                []string{"evidence/replay-pix.mjs"},
				fieldExpectExitCode:      0,
				"expect_output_contains": "8000 intents, 8080 callbacks, 8000 journal rows",
				fieldEmitOutput:          true,
			},
			pixPost("replay-result", pixNote, "@ledger Replay reconciled 8,000 intents and 8,080 callbacks. All 60 "+
				"duplicate-callback cases and 20 late acknowledgements produced one debit per "+
				"intent."),
			pixDone(
				pixReplayMember,
				"0 duplicate ledger entries · 0 duplicate provider debits · R$0.00 residual drift in "+
					"the replay.",
			),
		),
		pixTurn(
			"review-gate",
			releaseBrief,
			pixRead(pixRelease),
			pixEvidence(
				"rollout-gates",
				"Read the rollout thresholds and owners",
				"Costa timeout rate,below 1.0%,0.225%",
			),
			pixCapture(
				"route-replay",
				pixRouteSeries,
				"Costa replay · 18 timeouts in 8,000 intents (0.225%). Worst five-minute p95: 510 ms.",
			),
			pixCapture(
				"gates",
				"Release decision",
				"Candidate: 5% on Costa for 30 minutes. Serra stays at 0%. Halt intake on any breach.",
			),
			pixPost(
				"gate-owner",
				pixNote,
				"@risk @ledger Check the gate sheet. Traffic owns latency and timeouts. Ledger owns "+
					"duplicate debits and residual drift.",
			),
			pixDone(pixRelease, "The candidate meets all five gates. The operator must authorize the limited canary "+
				"or hold both routes."),
		),
	}
}
