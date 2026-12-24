package swarm

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/sessionpanel"
	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

// Invariant: a swarm has one structured end, and each view of that end has the same facts.
// Owner: the Swarm extension store and tools. Suite: this file.
func TestResult(t *testing.T) {
	t.Parallel()
	t.Run("Should validate each field of the result and accept the limits [UT-001]", testFinishValidation)
	t.Run("Should refuse an unknown item and an open swarm [UT-002]", testMarkHandledValidation)
	t.Run("Should derive the outcome from the final tasks [UT-003]", testDeriveOutcome)
	t.Run("Should keep a reported task finished and close the others [UT-004]", testTaskState)
	t.Run("Should return the result only when a structured field exists [UT-006]", testStatusResult)
	t.Run("Should show no cost in the live tree and keep the stored amount [UT-018]", testTreeWithoutCost)
	t.Run("Should give the same result in status, panel and headless text [IT-001]", testResultViews)
	t.Run("Should count the open items after a repeat, a reopened store and a clear [IT-002]", testMarkHandled)
	t.Run("Should refuse a caller that is not the operator [IT-003]", testMarkHandledCaller)
	t.Run("Should keep the first outcome after an interrupted finish [IT-004]", testFinishKeepsOutcome)
	t.Run("Should derive the outcome at the time of the call [IT-015]", testFinishDerivesOutcome)
}

type failureFacts struct {
	Code    string `json:"domain_code"`
	Details struct {
		Field  string `json:"field"`
		Limit  int    `json:"limit"`
		Actual int    `json:"actual"`
	} `json:"details"`
}

func readFailure(t *testing.T, err error) failureFacts {
	t.Helper()
	var facts failureFacts
	rpc, ok := errors.AsType[*sdk.RPCError](err)
	if !ok {
		t.Fatalf("error = %v, want a tool failure", err)
	}
	if err := json.Unmarshal(rpc.Data, &facts); err != nil {
		t.Fatal(err)
	}
	return facts
}

func testFinishValidation(t *testing.T) {
	t.Parallel()
	link := resultLink{Label: "Pull request", URL: "https://example.com/pull/1"}
	for _, tc := range []struct {
		name   string
		change func(*finishInput)
		want   failureFacts
	}{
		{name: "an unknown outcome", change: func(in *finishInput) { in.Outcome = "done" },
			want: invalidField("outcome")},
		{name: "a long result", change: func(in *finishInput) { in.Result = strings.Repeat("é", 201) },
			want: overLimit(200, 201)},
		{name: "a result with a line break", change: func(in *finishInput) { in.Result = "One\ntwo" },
			want: invalidField("result")},
		{name: "a long proof", change: func(in *finishInput) { in.Proof = strings.Repeat("é", 161) },
			want: overLimit(160, 161)},
		{name: "a link that is not http", change: func(in *finishInput) {
			in.Links = []resultLink{{Label: "Script", URL: "javascript:alert(1)"}}
		}, want: invalidField("links[0].url")},
		{name: "nine links", change: func(in *finishInput) { in.Links = slices.Repeat([]resultLink{link}, 9) },
			want: overLimit(8, 9)},
		{name: "a left item without a title", change: func(in *finishInput) { in.Left = []leftInput{{Detail: "Why"}} },
			want: invalidField("left[0].title")},
		{name: "thirteen left items", change: func(in *finishInput) {
			in.Left = slices.Repeat([]leftInput{{Title: "Approve"}}, 13)
		}, want: overLimit(12, 13)},
		{name: "no summary", change: func(in *finishInput) { in.Summary = " " }, want: invalidField("summary")},
	} {
		t.Run("Should refuse "+tc.name, func(t *testing.T) {
			t.Parallel()
			in := finishInput{Summary: "Ready."}
			tc.change(&in)
			if got := readFailure(t, in.validate(false)); got != tc.want {
				t.Fatalf("failure = %+v, want %+v", got, tc.want)
			}
		})
	}
	limits := finishInput{
		Summary: "Ready.", Outcome: outcomePartly,
		Result: strings.Repeat("é", maxResultText), Proof: strings.Repeat("é", maxResultProof),
		Links: slices.Repeat([]resultLink{{
			Label: strings.Repeat("é", maxLinkLabel),
			URL:   link.URL + strings.Repeat("a", maxLinkURL-len(link.URL)),
		}}, maxResultLinks),
		Left: slices.Repeat([]leftInput{{
			Title: strings.Repeat("é", maxLeftTitle), Detail: strings.Repeat("é", maxLeftDetail),
		}}, maxLeftItems),
	}
	if err := limits.validate(false); err != nil {
		t.Fatalf("values at the limits = %v", err)
	}
}

func invalidField(field string) failureFacts {
	facts := failureFacts{Code: "invalid_input"}
	facts.Details.Field = field
	return facts
}

func overLimit(limit, actual int) failureFacts {
	facts := failureFacts{Code: "too_large"}
	facts.Details.Limit, facts.Details.Actual = limit, actual
	return facts
}

func testMarkHandledValidation(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t)
	operator := operatorCall(c, "sess-lead")
	_, err := markHandled(t.Context(), operator, markHandledInput{Item: 1, Handled: true})
	wantCode(t, err, codeSwarmState)
	if _, err := finish(t.Context(), c, finishInput{
		Summary: "Ready.", Left: []leftInput{{Title: "Approve"}, {Title: "Publish"}},
	}); err != nil {
		t.Fatal(err)
	}
	in := markHandledInput{Item: 3, Handled: true}
	in.SwarmID = id
	_, err = markHandled(t.Context(), operator, in)
	if got := readFailure(t, err); got != invalidField("item") {
		t.Fatalf("item 3 of 2 = %+v", got)
	}
}

func testDeriveOutcome(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		tasks []taskStatus
		want  runOutcome
	}{
		{tasks: []taskStatus{taskClosed, taskClosed, taskClosed}, want: outcomeCancelled},
		{tasks: []taskStatus{taskClosed, taskFinished, taskClosed}, want: outcomePartly},
		{tasks: []taskStatus{taskFinished, taskFinished, taskFinished}},
		{},
	} {
		if got := deriveOutcome(tc.tasks); got != tc.want {
			t.Errorf("outcome of %v = %q, want %q", tc.tasks, got, tc.want)
		}
	}
}

func testTaskState(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		member        memberRecord
		swarmFinished bool
		want          taskStatus
	}{
		{name: "open and live", member: memberRecord{state: stateLive, assignmentState: "open"}, want: taskOpen},
		{name: "finished", want: taskFinished,
			member: memberRecord{state: stateLive, assignmentState: stateFinished, doneSummarySeq: 4}},
		{name: "opened again and live", want: taskOpen,
			member: memberRecord{state: stateLive, assignmentState: "open", doneSummarySeq: 4}},
		{name: "opened again, reported and left", want: taskFinished,
			member: memberRecord{state: stateRetired, assignmentState: "open", doneSummarySeq: 4}},
		{name: "not reported and left", want: taskClosed,
			member: memberRecord{state: stateRetired, assignmentState: "open"}},
		{name: "not reported in a finished swarm", want: taskClosed, swarmFinished: true,
			member: memberRecord{state: stateLive, assignmentState: "open"}},
	} {
		if got := taskState(tc.member, tc.swarmFinished); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func completeResult() finishInput {
	return finishInput{
		Summary: "The stream now flushes at the end of a turn.",
		Outcome: outcomeDelivered,
		Result:  "The last lines of an answer no longer disappear.",
		Links:   []resultLink{{Label: "Open pull request #2391", URL: "https://example.com/pull/2391"}},
		Proof:   "76 checks passed",
		Left:    []leftInput{{Title: "Tell users to restart the app", Detail: "After the update"}, {Title: "Publish"}},
	}
}

func testStatusResult(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		in   finishInput
		want string
	}{
		{name: "Should return each structured field", in: completeResult(), want: `{"outcome":"delivered",` +
			`"sentence":"The last lines of an answer no longer disappear.",` +
			`"links":[{"label":"Open pull request #2391","url":"https://example.com/pull/2391"}],` +
			`"proof":"76 checks passed","left":[{"id":1,"title":"Tell users to restart the app",` +
			`"detail":"After the update","handled":false},{"id":2,"title":"Publish","handled":false}]}`},
		{name: "Should omit the result of a plain finish", in: finishInput{Summary: "Ready."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, id, _ := messageFixture(t)
			if _, err := finish(t.Context(), c, tc.in); err != nil {
				t.Fatal(err)
			}
			report, err := status(t.Context(), c, statusInput{SwarmID: id, Compact: true})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			if got := string(fields["result"]); got != tc.want {
				t.Fatalf("result = %s, want %s", got, tc.want)
			}
		})
	}
}

func readPanelTree(t *testing.T, c call, id string) *contracts.Panel {
	t.Helper()
	source, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{
		SessionID: "sess-lead", SwarmID: id,
	})
	if err != nil || source.Tree == nil || source.Tree.Header == nil || len(source.Tree.Tabs) == 0 {
		t.Fatalf("panel = %+v, %v", source, err)
	}
	return source.Tree
}

// headlessPanel gives the tree to the daemon, as `compozy session panel read` does.
func headlessPanel(t *testing.T, tree *contracts.Panel) (text, wire string) {
	t.Helper()
	raw, err := json.Marshal(tree)
	if err != nil {
		t.Fatal(err)
	}
	var host extensionprotocol.Panel
	if err := json.Unmarshal(raw, &host); err != nil {
		t.Fatal(err)
	}
	return sessionpanel.TextFormat{}.Render(&host), string(raw)
}

func overviewBlock(t *testing.T, tree *contracts.Panel, role string) contracts.PanelBlock {
	t.Helper()
	blocks := tree.Tabs[0].Blocks
	index := slices.IndexFunc(blocks, func(block contracts.PanelBlock) bool { return block.Role == role })
	if index < 0 {
		t.Fatalf("Overview has no block with role %q: %+v", role, blocks)
	}
	return blocks[index]
}

func testTreeWithoutCost(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t)
	host.onRequest = func(method sdk.HostAPIMethod, _, out any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsUsageSummary {
			return false, nil
		}
		*out.(*contracts.SessionsUsageSummaryResult) = contracts.SessionsUsageSummaryResult{
			Complete: true, Sessions: []contracts.SessionUsageRow{{
				SessionID: "sess-lead",
				Usage: contracts.SessionUsage{
					TotalTokens: new(int64(30)), TotalCost: new(4321.75), CostCurrency: "USD",
				},
			}},
		}
		return true, nil
	}
	usage, err := readSwarmUsage(t.Context(), c, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := storeUsageSample(t.Context(), c.db, id, usage, nil, false); err != nil {
		t.Fatal(err)
	}
	text, wire := headlessPanel(t, readPanelTree(t, c, id))
	for _, sign := range []string{"$", "USD", "4321"} {
		if strings.Contains(text, sign) || strings.Contains(wire, sign) {
			t.Errorf("the panel shows %q: %s", sign, text)
		}
	}
	report, err := readStatus(t.Context(), c.db, id)
	if err != nil || report.Usage.cost != 4321.75 || report.Usage.costCurrency != "USD" {
		t.Fatalf("stored usage = %+v, %v", report.Usage, err)
	}
}

func testResultViews(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api")
	host.onRequest = func(method sdk.HostAPIMethod, _, out any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsUsageSummary {
			return false, nil
		}
		*out.(*contracts.SessionsUsageSummaryResult) = contracts.SessionsUsageSummaryResult{
			Complete: true, Sessions: []contracts.SessionUsageRow{{
				SessionID: "sess-api", Usage: contracts.SessionUsage{TotalTokens: new(int64(120))},
			}},
		}
		return true, nil
	}
	in := completeResult()
	ended, err := finish(t.Context(), c, in)
	if err != nil || ended.State != stateFinished || ended.Outcome != in.Outcome {
		t.Fatalf("finish = %+v, %v", ended, err)
	}
	report, err := status(t.Context(), c, statusInput{SwarmID: id})
	if err != nil || report.Result == nil || report.Result.Outcome != in.Outcome ||
		report.Result.Sentence != in.Result || !slices.Equal(report.Result.Links, in.Links) ||
		len(report.Result.Left) != len(in.Left) {
		t.Fatalf("status result = %+v, %v", report.Result, err)
	}

	tree := readPanelTree(t, c, id)
	header := tree.Header
	if header.Outcome != string(in.Outcome) || header.Text != in.Result || header.Proof != in.Proof ||
		len(header.Links) != 1 || header.Links[0].URL != in.Links[0].URL || header.Links[0].Label != in.Links[0].Label {
		t.Fatalf("panel header = %+v", header)
	}
	text, _ := headlessPanel(t, tree)
	for _, want := range []string{"Delivered", in.Result, in.Proof, in.Links[0].URL, in.Summary} {
		if !strings.Contains(text, want) {
			t.Errorf("headless text has no %q:\n%s", want, text)
		}
	}
	left := overviewBlock(t, tree, roleLeft)
	if len(left.Groups) != 1 || len(left.Groups[0].Rows) != len(in.Left) {
		t.Fatalf("left block = %+v", left)
	}
	for i, row := range left.Groups[0].Rows {
		if row.Title != in.Left[i].Title || row.Handled || len(row.Actions) != 1 ||
			row.Actions[0].Tool != "ext__swarm__mark_handled" || !strings.Contains(text, in.Left[i].Title) {
			t.Fatalf("left row %d = %+v", i, row)
		}
	}
	tokens := overviewBlock(t, tree, roleTokens)
	if len(tokens.Groups) != 1 || len(tokens.Groups[0].Rows) != 1 {
		t.Fatalf("tokens of the members = %+v", tokens)
	}
	if row := tokens.Groups[0].Rows[0]; row.Title != "api" || row.Code != tokensUnassigned ||
		row.Tokens == nil || *row.Tokens != 120 {
		t.Fatalf("tokens of api = %+v", row)
	}
}

func testMarkHandled(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t)
	if _, err := finish(t.Context(), c, completeResult()); err != nil {
		t.Fatal(err)
	}
	mark := func(handled bool, want int) {
		t.Helper()
		in := markHandledInput{Item: 1, Handled: handled}
		in.SwarmID = id
		got, err := markHandled(t.Context(), operatorCall(c, "sess-lead"), in)
		if err != nil || got != (markHandledResult{SwarmID: id, Item: 1, Handled: handled, Open: want}) {
			t.Fatalf("mark handled %t = %+v, %v; want %d open", handled, got, err, want)
		}
	}
	mark(true, 1)
	mark(true, 1)

	c.db = reopenStore(t, c.db, c.db.dir)
	report, err := readStatus(t.Context(), c.db, id)
	if err != nil || report.Result == nil || !report.Result.Left[0].Handled || report.Result.Left[1].Handled {
		t.Fatalf("items after a reopened store = %+v, %v", report.Result, err)
	}
	if open := number(t, c.db, "SELECT COUNT(*) FROM swarm_left WHERE handled_at IS NULL"); open != 1 {
		t.Fatalf("open items after a reopened store = %d, want 1", open)
	}
	mark(false, 2)
}

func testMarkHandledCaller(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t, "api")
	if _, err := finish(t.Context(), c, completeResult()); err != nil {
		t.Fatal(err)
	}
	daemon := c
	daemon.caller = sdk.ToolCaller{Kind: "daemon"}
	for name, caller := range map[string]call{"lead": c, "member": memberCall(c, "api"), "daemon": daemon} {
		in := markHandledInput{Item: 1, Handled: true}
		in.SwarmID = id
		_, err := markHandled(t.Context(), caller, in)
		if got := domainError(err); got != "forbidden" {
			t.Errorf("%s error = %v, want forbidden", name, err)
		}
	}
	if number(t, c.db, "SELECT COUNT(*) FROM swarm_left WHERE handled_at IS NOT NULL") != 0 {
		t.Fatal("a refused call changed an item")
	}
}

// interruptFirstArchive makes one archive fail, so the finish stops after some members retired.
func interruptFirstArchive(t *testing.T, host *testHost, session string) {
	t.Helper()
	failed := false
	host.onRequest = func(method sdk.HostAPIMethod, in, _ any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsArchive && method != sdk.HostAPIMethodSessionsStop {
			return false, nil
		}
		if method == sdk.HostAPIMethodSessionsArchive && lifecycleTargetID(t, in) == session && !failed {
			failed = true
			return true, errInterrupted
		}
		return true, nil
	}
}

func testFinishKeepsOutcome(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api", "docs")
	interruptFirstArchive(t, host, "sess-docs")
	first := completeResult()
	if _, err := finish(t.Context(), c, first); !errors.Is(err, errInterrupted) ||
		number(t, c.db, "SELECT COUNT(*) FROM members WHERE state = 'retired'") != 1 {
		t.Fatalf("interrupted finish = %v", err)
	}
	second, err := finish(t.Context(), c, finishInput{
		Summary: "Changed.", Outcome: outcomeCancelled, Result: "Changed.", Left: []leftInput{{Title: "Changed"}},
	})
	if err != nil || second.State != stateFinished || second.Outcome != outcomeDelivered {
		t.Fatalf("second finish = %+v, %v", second, err)
	}
	report, err := readStatus(t.Context(), c.db, id)
	if err != nil || report.State != stateFinished || report.finalSummary != first.Summary || report.Result == nil ||
		report.Result.Outcome != outcomeDelivered || report.Result.Sentence != first.Result ||
		len(report.Result.Left) != len(first.Left) {
		t.Fatalf("stored result = %+v, %v", report.Result, err)
	}
}

func testFinishDerivesOutcome(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api", "docs")
	derive := finishInput{DeriveOutcome: true}
	derive.SwarmID = id
	_, err := finish(t.Context(), c, derive)
	if got := readFailure(t, err); got != invalidField("derive_outcome") {
		t.Fatalf("derive_outcome from the lead = %+v", got)
	}

	// The dialog is open here. The report that comes before the call counts.
	before := readPanelTree(t, c, id)
	if tasks := overviewBlock(t, before, roleTasks); tasks.Total != 2 || tasks.Segments[0].Value != 0 {
		t.Fatalf("tasks before the report = %+v", tasks)
	}
	if _, err := done(t.Context(), memberCall(c, "api"), doneInput{Summary: "Ready.", RequestID: "api"}); err != nil {
		t.Fatal(err)
	}
	interruptFirstArchive(t, host, "sess-docs")
	operator := operatorCall(c, "sess-lead")
	if _, err := finish(t.Context(), operator, derive); !errors.Is(err, errInterrupted) {
		t.Fatalf("interrupted finish = %v", err)
	}
	again := finishInput{Summary: "Changed.", Outcome: outcomeCancelled}
	again.SwarmID = id
	ended, err := finish(t.Context(), operator, again)
	if err != nil || ended.Outcome != outcomePartly {
		t.Fatalf("finish = %+v, %v; want %s", ended, err, outcomePartly)
	}
	report, err := readStatus(t.Context(), c.db, id)
	if err != nil || report.finalSummary != "The operator closed the swarm. 1 of 2 tasks finished." ||
		report.Assignments != (assignmentCounts{Total: 2, Finished: 1, Closed: 1}) {
		t.Fatalf("stored end = %q, %+v, %v", report.finalSummary, report.Assignments, err)
	}
}
