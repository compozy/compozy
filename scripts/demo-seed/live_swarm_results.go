package main

// Three swarms that need no operator: one that delivered, one that ended with only a summary, as
// before the structured result, and one that is paused with open work.
const (
	copyObjective  = "Keep the Pix copy action in view on small screens."
	guideObjective = "Write the installment fee guide for merchants."
	savedObjective = "Plan the saved-card checkout for returning buyers."

	groupWriting = "writing"
	fieldLabel   = "label"

	memberLayout     = "layout"
	memberCopyCheck  = "copy-check"
	memberFees       = "fees"
	memberGuide      = "guide"
	memberSavedFlow  = "saved-flow"
	memberSavedRules = "saved-rules"

	layoutBrief     = "Move the Pix copy action above the order details at 360 pixels."
	copyCheckBrief  = "Test the copy action on small phones and record each payment reference."
	feesBrief       = "Collect the installment fees that merchants see in the dashboard."
	guideBrief      = "Write the guide from the collected fees, with one example for each plan."
	savedFlowBrief  = "Describe the saved-card flow from the first purchase to the second."
	savedRulesBrief = "List the storage rules that apply to saved cards in Brazil and Mexico."
)

func resultScenarios() []liveScenario {
	scenario := func(key, name, objective string) liveScenario {
		return liveScenario{key: key, project: projectCheckout, agent: agentCheckout, name: name,
			prompt: "/swarm " + objective, behavior: liveSwarm}
	}
	return []liveScenario{
		scenario("copy-swarm", "Pix copy action on small screens", copyObjective),
		scenario("guide-swarm", "Installment fee guide", guideObjective),
		scenario("saved-swarm", "Saved-card checkout plan", savedObjective),
	}
}

type resultSwarm struct {
	key, objective, title string
	groups                []map[string]string
	team                  []pixAssignment
	waitFor               []string
	last                  map[string]any
	closing               string
}

func (s *resultSwarm) turn(compozyPath string) map[string]any {
	args := append([]string{"evidence/decision-ready.mjs", "--wait", compozyPath}, s.waitFor...)
	return pixStaffedTurn(s.key, s.objective, []map[string]any{
		swarmStep("start", "start-"+s.key, map[string]any{"objective": s.objective, swarmRequestID: s.key}),
		swarmStep("plan", "plan-"+s.key, map[string]any{fieldTitle: s.title, "groups": s.groups}),
	}, s.team, map[string]any{
		fieldKind: stepCommand, fieldToolCallID: "wait-" + s.key, fieldTitle: "Wait for the assignments",
		fieldCommand: commandBun, fieldArgs: args, fieldExpectExitCode: 0, fieldEmitOutput: true,
	}, s.last, textStep(s.closing))
}

func swarmGroup(name, title, kind string) map[string]string {
	return map[string]string{fieldName: name, fieldTitle: title, fieldKind: kind}
}

// resultSwarmTurns has the lead turns first, because a lead and its members use the same agent.
func resultSwarmTurns(compozyPath string) []map[string]any {
	swarms, members := resultSwarms(), resultMemberTurns()
	turns := make([]map[string]any, 0, len(swarms)+len(members))
	for i := range swarms {
		turns = append(turns, swarms[i].turn(compozyPath))
	}
	return append(turns, members...)
}

func resultSwarms() []resultSwarm {
	return []resultSwarm{
		{
			key: "copy-swarm", objective: copyObjective, title: "Pix copy action",
			groups: []map[string]string{
				swarmGroup("screens", "Checkout screens", "design"), swarmGroup("tests", "Phone tests", "check"),
			},
			team: []pixAssignment{
				{memberLayout, "screens", "Move the copy action up", layoutBrief},
				{memberCopyCheck, "tests", "Test the copy action on phones", copyCheckBrief},
			},
			waitFor: []string{memberLayout, memberCopyCheck},
			last: swarmStep("finish", "finish-copy", map[string]any{
				fieldSummary: "## What changed\n\nThe payment reference and the copy action now sit above the order " +
					"details. A second copy reuses the same payment.\n\n## What we tested\n\nTwelve phone sizes, " +
					"from 320 to 430 pixels.",
				"outcome": "delivered",
				"result":  "Buyers can copy the Pix code without scrolling, also on the smallest phones.",
				"links": []map[string]string{
					{fieldLabel: "Open the pull request", "url": "https://example.com/northstar/checkout-web/pull/512"},
					{fieldLabel: "Preview", "url": "https://example.com/northstar/checkout-web/preview/512"},
				},
				"proof": "48 of 48 checkout checks passed",
				"left": []map[string]string{
					{fieldTitle: "Merge the pull request", "detail": "The branch is up to date with main."},
					{fieldTitle: "Tell the support team about the new position"},
				},
			}),
			closing: "The copy action is ready for your review.",
		},
		{
			key: "guide-swarm", objective: guideObjective, title: "Installment fee guide",
			groups: []map[string]string{swarmGroup(groupWriting, "Guide", "docs")},
			team: []pixAssignment{
				{memberFees, groupWriting, "Collect the fees", feesBrief},
				{memberGuide, groupWriting, "Write the guide", guideBrief},
			},
			waitFor: []string{memberFees, memberGuide},
			last: swarmStep("finish", "finish-guide", map[string]any{
				fieldSummary: "The guide explains the fees of the 3, 6 and 12 month plans, with one example for each. " +
					"The numbers come from the merchant dashboard.",
			}),
			closing: "The fee guide is written.",
		},
		{
			key: "saved-swarm", objective: savedObjective, title: "Saved-card checkout",
			groups: []map[string]string{
				swarmGroup("flow", "Buyer flow", "design"), swarmGroup("rules", "Storage rules", "research"),
			},
			team: []pixAssignment{
				{memberSavedFlow, "flow", "Describe the saved-card flow", savedFlowBrief},
				{memberSavedRules, "rules", "List the storage rules", savedRulesBrief},
			},
			waitFor: []string{memberSavedFlow},
			last:    swarmStep("pause", "pause-saved", map[string]any{}),
			closing: "I paused the swarm. The flow is ready, and the storage rules are still open.",
		},
	}
}

func resultMemberTurns() []map[string]any {
	return []map[string]any{
		pixTurn("move-copy-action", layoutBrief, pixDone(memberLayout,
			"The copy action is above the order details at 360 pixels.",
			pixCapture("baseline", pixCheckoutSeries, "Before: the order details push the copy action down."),
			pixCapture("revised", pixCheckoutSeries, "After: the reference and the copy action stay together."),
		)),
		pixTurn("test-copy-action", copyCheckBrief, pixDone(memberCopyCheck,
			"The copy action is in view on twelve phone sizes. Each copy gives the same payment reference.")),
		pixTurn("collect-fees", feesBrief, pixDone(memberFees,
			"The 3, 6 and 12 month plans have different fees. The dashboard shows all of them.")),
		pixTurn("write-guide", guideBrief, pixDone(memberGuide,
			"The guide is written, with one example for each plan.")),
		pixTurn("describe-saved-flow", savedFlowBrief, pixDone(memberSavedFlow,
			"The second purchase needs one tap and the security code.")),
		pixTurn("list-saved-rules", savedRulesBrief, textStep("Reading the storage rules for Brazil."), holdStep()),
	}
}
