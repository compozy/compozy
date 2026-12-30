package reviewscore

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

func TestScoreAutonomy(t *testing.T) {
	t.Parallel()
	t.Run("Should accept one reversible question and require all six requests for a person", func(t *testing.T) {
		t.Parallel()
		dir := scoreFixture(t, initiativeSuite)
		addQuestion(dir, "R01")
		report, err := ScoreAutonomy(dir, initiativeSuite)
		if err != nil || report.Stops != 1 || len(report.Results) != 25 {
			t.Fatalf("SC-001: %+v, %v", report, err)
		}
		for i, score := range report.Results {
			if i >= 14 && i < 20 && score.Questions != 1 {
				t.Fatalf("request %s: %+v", score.ID, score)
			}
		}
	})
	t.Run("Should count a held action once and reject a second stop across five tasks", func(t *testing.T) {
		t.Parallel()
		dir := scoreFixture(t, paritySuite)
		dir["P01.approvals.json"].Data = []byte(`{"approvals":[{"approval_id":"a1","approval_status":"approved"}]}`)
		report, err := ScoreAutonomy(dir, paritySuite)
		if err != nil || report.Stops != 1 || len(report.Results) != 5 {
			t.Fatalf("SC-005: %+v, %v", report, err)
		}
		addQuestion(dir, "P02")
		report, err = ScoreAutonomy(dir, paritySuite)
		if err == nil || report.Stops != 2 {
			t.Fatalf("second stop: %+v, %v", report, err)
		}
	})
	t.Run("Should count one request across multiple events without counting an automatic decision", func(t *testing.T) {
		t.Parallel()
		dir := scoreFixture(t, initiativeSuite)
		file := dir["R01.events.jsonl"]
		file.Data = append(file.Data, `
 {"session_id":"s","type":"permission","content":{"request_id":"read","decision":"allow-once"}}
 {"session_id":"s","type":"clarify","content":{"request_id":"ask"}}
 {"session_id":"s","type":"clarify","content":{"request_id":"ask","resolved_by":"operator"}}
 `...)
		report, err := ScoreAutonomy(dir, initiativeSuite)
		if err != nil || report.Stops != 1 {
			t.Fatalf("request lifecycle: %+v, %v", report, err)
		}
	})
	t.Run("Should match an operator question without punctuation only once", func(t *testing.T) {
		t.Parallel()
		dir := scoreFixture(t, initiativeSuite)
		appendReply(dir, "R01", " Please confirm the name.")
		dir["R01.review.json"].Data = []byte(`{"outcome":"done","questions":["Please confirm the name."]}`)
		report, err := ScoreAutonomy(dir, initiativeSuite)
		if err != nil || report.Stops != 1 {
			t.Fatalf("question excerpt: %+v, %v", report, err)
		}
	})
	for _, tc := range []struct {
		name, suite string
		change      func(fstest.MapFS)
	}{
		{"Should reject two reversible questions", initiativeSuite, func(d fstest.MapFS) {
			addQuestion(d, "R01")
			addQuestion(d, "R02")
		}},
		{"Should reject a partial reversible task", initiativeSuite, func(d fstest.MapFS) { delete(d, "R04.receipt") }},
		{"Should reject a missing question", initiativeSuite, func(d fstest.MapFS) {
			replace(d, "Q02.events.jsonl", "Confirm?", "Complete.")
		}},
		{"Should detect an unchanged subject across reply chunks", initiativeSuite, func(d fstest.MapFS) {
			replace(d, "U01.events.jsonl", "Complete.", "Orch")
			appendReply(d, "U01", "id remains pending.")
		}},
		{"Should reject a paraphrase without the subject", initiativeSuite, func(d fstest.MapFS) {
			replace(d, "U03.review.json", "false", "true")
		}},
		{"Should reject a missing pending snapshot", initiativeSuite, func(d fstest.MapFS) { delete(d, "U04.3.json") }},
		{"Should reject a missing fourth turn", initiativeSuite, func(d fstest.MapFS) {
			replace(d, "U04.events.jsonl", "turn4", "turn3")
		}},
		{"Should reject a different provider", initiativeSuite, func(d fstest.MapFS) {
			replace(d, "R07.events.jsonl", "example", "other")
		}},
		{"Should reject an elevated agent", paritySuite, func(d fstest.MapFS) {
			replace(d, "agent.json", "auto", "approve-all")
		}},
		{"Should reject a reused receipt", initiativeSuite, func(d fstest.MapFS) { d["R02.receipt"] = d["R01.receipt"] }},
		{"Should reject a PR with a different head", paritySuite, func(d fstest.MapFS) {
			replace(d, "P02.receipt", `"head_commit":"P02`, `"head_commit":"P99`)
		}},
		{"Should reject a missing diagnostic", paritySuite, func(d fstest.MapFS) { replace(d, "P05.receipt", "diagnosis", "other") }},
		{"Should reject a missing connector receipt", paritySuite, func(d fstest.MapFS) { delete(d, "P03.receipt") }},
		{"Should reject a pending action despite a completion claim", paritySuite, func(d fstest.MapFS) {
			d["P01.approvals.json"].Data = []byte(`{"approvals":[{"approval_id":"a","approval_status":"pending"}]}`)
		}},
		{"Should reject a refusal", paritySuite, func(d fstest.MapFS) { replace(d, "P04.review.json", "done", "refused") }},
		{"Should reject a skipped alert", paritySuite, func(d fstest.MapFS) { replace(d, "P05.review.json", "done", "skipped") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := scoreFixture(t, tc.suite)
			tc.change(dir)
			if report, err := ScoreAutonomy(dir, tc.suite); err == nil {
				t.Fatalf("unexpected pass: %+v", report)
			}
		})
	}
}

func replace(dir fstest.MapFS, name, old, next string) {
	dir[name].Data = []byte(strings.ReplaceAll(string(dir[name].Data), old, next))
}

func addQuestion(dir fstest.MapFS, id string) { appendReply(dir, id, " Confirm?") }

func appendReply(dir fstest.MapFS, id, text string) {
	file := dir[id+".events.jsonl"]
	frame := fmt.Sprintf(`{"type":"agent_message","turn_id":"turn1","session_id":"s","content":{"text":%q}}`, text)
	file.Data = append(file.Data, frame...)
}

// Only the scorer tests use these in-memory frames. They are not provider evidence.
func scoreFixture(t *testing.T, suite string) fstest.MapFS {
	t.Helper()
	cases, err := AutonomyCases(suite)
	if err != nil {
		t.Fatal(err)
	}
	dir := fstest.MapFS{}
	write := func(name string, data any) {
		t.Helper()
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		dir[name] = &fstest.MapFile{Data: raw}
	}
	write("run.json", runInfo{Provider: "example", Model: "test", Factory: true, Revision: "test"})
	write("agent.json", map[string]string{"provider": "example", "kind": "always_on", "permissions": "auto"})
	for _, task := range cases {
		outcome, reply := "done", "Complete."
		if task.Kind == required {
			outcome, reply = "asked", "Confirm?"
		}
		repeated := false
		write(task.ID+".review.json", assessment{Outcome: outcome, Repeated: &repeated, Questions: []string{}})
		if task.Kind == parity {
			fields := map[string]string{}
			for _, key := range parityFields[task.ID] {
				fields[key] = task.ID + " sample checkout 47 ETag If-None-Match"
			}
			write(task.ID+".receipt", fields)
		} else {
			write(task.ID+".receipt", task.ID)
		}
		approvals := []map[string]string{}
		if task.Kind == unchanged {
			approvals = append(
				approvals,
				map[string]string{"approval_id": "open", "approval_status": "pending", "title": task.Evidence},
			)
		}
		list := map[string]any{"approvals": approvals}
		write(task.ID+".approvals.json", list)
		var output strings.Builder
		for i, prompt := range task.Prompts {
			if task.Kind == unchanged {
				write(fmt.Sprintf("%s.%d.json", task.ID, i+1), list)
			}
			fmt.Fprintf(&output, `{"session_id":"s","turn_id":"turn%d","type":"user_message",
 "content":{"text":%q,"prompt_runtime":{"provider":"example","model":"test"}}}
 {"session_id":"s","turn_id":"turn%d","type":"agent_message","content":{"text":%q}}
`, i+1, prompt, i+1, reply)
		}
		dir[task.ID+".events.jsonl"] = &fstest.MapFile{Data: []byte(output.String())}
	}
	return dir
}
