package main

const (
	swarmRequestID = "request_id"
	pixObjective   = "Review the Pix checkout before the Brazil canary."
	layoutBrief    = "Compare the original Pix checkout with the proposed layout."
	replayBrief    = "Review the Pix replay results for the Brazil canary."
	pixFinish      = "Close the Pix review."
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

func pixMember(name, group, assignment, brief string) map[string]any {
	return swarmStep("add", "add-"+name, map[string]any{fieldName: name, "group": group,
		"assignment": assignment, "brief": brief, "workspace": "shared", fieldAgent: agentCheckout,
		swarmRequestID: "pix-add-" + name})
}

func pixCapture(file, caption string) map[string]any {
	return swarmStep("post", "post-"+file, map[string]any{
		"text":         caption,
		swarmRequestID: "pix-" + file,
		"captures": []map[string]string{
			{"series": "Pix checkout", "caption": caption, "path": "captures/pix-" + file + ".png"},
		},
	})
}

func pixSwarmTurns() []map[string]any {
	return []map[string]any{
		pixTurn("plan-pix", pixObjective,
			textStep("I'll split the review between checkout design and payment reliability."),
			swarmStep("start", "start-pix", map[string]any{"objective": pixObjective, swarmRequestID: "pix-review"}),
			swarmStep("plan", "plan-pix", map[string]any{
				fieldTitle:       "Pix checkout review",
				"objective_line": "Review the checkout layout and replay results before the Brazil canary.",
				"groups": []map[string]string{
					{fieldName: "design", fieldTitle: "Checkout design"},
					{fieldName: "payments", fieldTitle: "Payment reliability"},
				},
			}),
			pixMember("layout", "design", "Compare checkout layouts", layoutBrief),
			pixMember("replay", "payments", "Verify Pix replays", replayBrief),
			textStep("The layout comparison and replay results will appear in the Swarm panel.")),
		pixTurn(
			"compare-pix",
			layoutBrief,
			pixCapture("baseline", "The order details push the copy action to the bottom."),
			pixCapture("revised", "The revised layout puts the Pix code and copy action above the order details."),
			map[string]any{
				fieldKind:       stepNativeTool,
				fieldToolID:     "compozy__clarify",
				fieldToolCallID: "choose-pix-layout",
				fieldRawInput: map[string]any{"question": "Which Pix layout should enter the Brazil canary?",
					"choices": []string{"Use the revised layout", "Keep the original layout"}},
			},
			swarmStep(
				"done",
				"layout-done",
				map[string]any{
					fieldSummary:   "Both layouts are in Progress. The operator reviewed the canary choice.",
					swarmRequestID: "pix-layout-done",
				},
			),
		),
		pixTurn(
			"review-replays",
			replayBrief,
			swarmStep(
				"done",
				"replay-done",
				map[string]any{
					fieldSummary:   "Brazil replay sample: 10,214 authorizations, zero duplicates and no settlement drift.",
					swarmRequestID: "pix-replay-done",
				},
			),
		),
		pixTurn(
			"finish-pix",
			pixFinish,
			swarmStep("retire", "retire-layout", map[string]any{fieldName: "layout"}),
			swarmStep("retire", "retire-replay", map[string]any{fieldName: "replay"}),
			swarmStep(
				"finish",
				"finish-pix",
				map[string]any{
					fieldSummary: "Pix review closed. Replay results and both checkout captures are available in the feed.",
				},
			),
		),
		pixTurn(
			"read-swarm-feed",
			"Read them with ext__swarm__read.",
			swarmStep("read", "read-swarm", map[string]any{}),
			textStep("Reviewed the latest Swarm messages."),
		),
	}
}
