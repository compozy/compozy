//go:build integration

package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
)

// UT-011 and IT-011 cover the old PATCH and operator-only replay on both transports.
func TestAutomationCheckTransportParity(t *testing.T) {
	t.Parallel()
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})
	p := autonomyParity{t, h}
	const base = "/api/automation/"
	p.both(http.MethodGet, base+"trigger-templates", "", nil, 200, "file.changed")
	for _, header := range []string{agentidentity.HeaderSessionID, agentidentity.HeaderShellSession} {
		p.both(
			http.MethodPost,
			base+"discarded/missing/run",
			"",
			map[string]string{header: "agent"},
			403,
			"person_only",
		)
	}

	if err := os.WriteFile(filepath.Join(h.WorkspaceRoot, "watch.txt"), []byte("baseline"), 0600); err != nil {
		t.Fatal(err)
	}
	job := `{"name":"watch","agent_name":"coder","prompt":"Review changes","enabled":false,
		"scope":"workspace","workspace_id":"` + h.WorkspaceID + `","schedule":{"mode":"every","interval":"1h"},
		"precheck":{"kind":"file","with":{"path":"watch.txt"}}}`
	var created contract.JobResponse
	if err := json.Unmarshal(p.call("http", http.MethodPost, base+"jobs", job, nil, 201), &created); err != nil {
		t.Fatal(err)
	}
	path := base + "jobs/" + created.Job.ID
	p.call("uds", http.MethodPatch, path, `{"name":"watch-renamed"}`, nil, 200)
	p.both(http.MethodGet, path, "", nil, 200, "watch-renamed", "watch.txt")
	// A test that saves the baseline changes the second result to no_change.
	p.both(http.MethodPost, path+"/precheck/test", "", nil, 200, `"baseline"`)
	p.both(http.MethodGet, path+"/discarded", "", nil, 200, `"events":[]`)

	trigger := `{"name":"changes","agent_name":"coder","prompt":"Review changes","enabled":false,
		"scope":"workspace","workspace_id":"` + h.WorkspaceID + `","template_id":"file.changed",
		"template_config":{"path":"watch.txt"},"filter_rules":[{"field":"path","op":"contains","value":["watch"]}]}`
	var saved contract.TriggerResponse
	if err := json.Unmarshal(p.call("uds", http.MethodPost, base+"triggers", trigger, nil, 201), &saved); err != nil {
		t.Fatal(err)
	}
	path = base + "triggers/" + saved.Trigger.ID
	p.call("http", http.MethodPatch, path, `{"name":"changes-renamed"}`, nil, 200)
	p.both(
		http.MethodGet,
		path,
		"",
		nil,
		200,
		"changes-renamed",
		"source.changed",
		"file.changed",
		"watch.txt",
		"contains",
	)
	p.both(http.MethodGet, path+"/discarded", "", nil, 200, `"events":[]`)
}
