package acp

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/toolmeta"
)

func newProvenance(t *testing.T, servers ...string) *HostedProvenance {
	t.Helper()
	refs := make([]toolmeta.HostedServerRef, 0, len(servers))
	for _, server := range servers {
		wire := map[string]string{"list": "mcp__" + server + "__list"}
		if server == toolmeta.HostedServerName {
			wire = map[string]string{
				"compozy__skill_view": "compozy__skill_view",
				"compozy__tool_call":  "compozy__tool_call",
			}
		}
		refs = append(refs, toolmeta.HostedServerRef{ServerName: server, WireMap: wire})
	}
	p := new(HostedProvenance)
	p.Begin(1, toolmeta.NewHostedServerSet(refs))
	t.Cleanup(p.Close)
	for _, server := range servers {
		if err := p.Bind(1, server, "bind-"+server); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func nextHostedEvent(t *testing.T, p *HostedProvenance, kind HostedRecordKind, seq uint64) HostedRecordEvent {
	t.Helper()
	select {
	case e, ok := <-p.Events():
		if !ok || e.Kind != kind || e.Sequence != seq || e.ObservedAt.IsZero() {
			t.Fatalf("event = %#v, want %s at %d", e, kind, seq)
		}
		return e
	case <-time.After(5 * time.Second):
		t.Fatalf("missing %s at %d", kind, seq)
		return HostedRecordEvent{}
	}
}

func testListReceipt(server string) ListReceipt {
	return ListReceipt{
		ServerName: server, Binding: "bind-" + server, LaunchGeneration: 1, TransportSequence: 7, Digest: "digest",
	}
}

func acknowledgeList(t *testing.T, p *HostedProvenance, r ListReceipt) uint64 {
	t.Helper()
	seq, err := p.MarkListRequested(r)
	if err != nil || seq == 0 || !p.HasListReceipt(r.LaunchGeneration, r.Binding) {
		t.Fatalf("list receipt %v = %d, %v", r, seq, err)
	}
	return seq
}

func codexListCall(server string) ProviderToolCall {
	return ProviderToolCall{
		LaunchGeneration: 1, Provider: "codex", Name: server + ": list",
		RawInput: map[string]any{"server": server, "tool": "list"},
	}
}

func TestHostedProvenanceReceipts(t *testing.T) {
	t.Parallel()
	t.Run("Should require an authenticated binding and a fresh list after release", func(t *testing.T) {
		t.Parallel()
		p := newProvenance(t, "foo_bar", "foo_bar_2")
		r := testListReceipt("foo_bar")
		call := codexListCall("foo_bar")
		if p.HasListReceipt(1, r.Binding) || p.Attribute(call, nil).Hosted {
			t.Fatal("binding alone authorized the call")
		}
		if _, err := p.MarkDelivered(r); !errors.Is(err, ErrHostedReceiptRefused) {
			t.Fatalf("delivery before list = %v", err)
		}
		for _, binding := range []string{"", "unknown", "bind-foo_bar_2"} {
			wrong := r
			wrong.Binding = binding
			if seq, err := p.MarkListRequested(wrong); seq != 0 || !errors.Is(err, ErrHostedReceiptRefused) {
				t.Fatalf("unexpected acknowledgment for %q: %d, %v", binding, seq, err)
			}
		}
		acknowledgeList(t, p, r)
		if !p.Attribute(call, nil).Hosted || p.Attribute(codexListCall("foo_bar_2"), nil).Hosted {
			t.Fatal("list evidence crossed sources")
		}
		if seq, err := p.MarkDelivered(r); seq != 2 || err != nil {
			t.Fatalf("delivery = %d, %v", seq, err)
		}
		seq := p.MarkReleased(1, r.Binding)
		if seq != 3 || p.HasListReceipt(1, r.Binding) || p.Attribute(call, nil).Hosted {
			t.Fatalf("release = %d, stale evidence", seq)
		}
		if err := p.Bind(1, r.ServerName, r.Binding); !errors.Is(err, ErrHostedReceiptRefused) {
			t.Fatalf("reused binding = %v", err)
		}
		if err := p.Bind(1, r.ServerName, "replacement"); err != nil {
			t.Fatal(err)
		}
		if _, err := p.MarkListRequested(r); !errors.Is(err, ErrHostedReceiptRefused) {
			t.Fatalf("late list = %v", err)
		}
		if _, err := p.MarkDelivered(r); !errors.Is(err, ErrHostedReceiptRefused) {
			t.Fatalf("late delivery = %v", err)
		}
		r.Binding = "replacement"
		r.TransportSequence = 1
		if p.Attribute(call, nil).Hosted {
			t.Fatal("replacement inherited the previous list")
		}
		acknowledgeList(t, p, r)
		if seq, err := p.MarkDelivered(r); seq != 5 || err != nil || !p.Attribute(call, nil).Hosted {
			t.Fatalf("replacement delivery = %d, %v", seq, err)
		}
		nextHostedEvent(t, p, HostedListRequested, 1)
		nextHostedEvent(t, p, HostedDelivered, 2)
		if e := nextHostedEvent(t, p, HostedReleased, 3); e.Binding != "bind-foo_bar" || e.ServerName != "foo_bar" {
			t.Fatalf("release = %#v", e)
		}
		nextHostedEvent(t, p, HostedListRequested, 4)
		if e := nextHostedEvent(t, p, HostedDelivered, 5); e.ListReceipt != r {
			t.Fatalf("delivery = %#v", e)
		}
	})

	t.Run("Should fence every observation and record the first prompt once per launch", func(t *testing.T) {
		t.Parallel()
		p := newProvenance(t, "alpha")
		r := testListReceipt("alpha")
		acknowledgeList(t, p, r)
		if p.MarkPromptDispatched(1) != 2 || p.MarkPromptDispatched(1) != 0 {
			t.Fatal("unexpected prompt sequence")
		}
		p.Begin(2, toolmeta.NewHostedServerSet([]toolmeta.HostedServerRef{{ServerName: "alpha"}}))
		p.Begin(1, toolmeta.HostedServerSet{})
		if p.MarkReleased(1, r.Binding) != 0 || p.MarkPromptDispatched(1) != 0 || p.HasListReceipt(1, r.Binding) ||
			p.MarkStartupReport(1, "alpha", true, "late") != 0 || p.Attribute(codexListCall("alpha"), nil).Hosted {
			t.Fatal("superseded launch affected the new launch")
		}
		if _, err := p.MarkListRequested(r); !errors.Is(err, ErrHostedReceiptRefused) {
			t.Fatalf("old generation = %v", err)
		}
		if err := p.Bind(2, "alpha", r.Binding); err != nil {
			t.Fatal(err)
		}
		if p.HasListReceipt(2, r.Binding) || p.MarkPromptDispatched(2) != 3 {
			t.Fatal("launch retained old evidence")
		}
		nextHostedEvent(t, p, HostedListRequested, 1)
		nextHostedEvent(t, p, HostedPromptDispatched, 2)
		if e := nextHostedEvent(t, p, HostedPromptDispatched, 3); e.LaunchGeneration != 2 {
			t.Fatalf("prompt = %#v", e)
		}
	})

	t.Run("Should order concurrent acknowledgments independently of publication", func(t *testing.T) {
		t.Parallel()
		p := newProvenance(t, "alpha")
		const count = 256
		events := p.Events()
		var wg sync.WaitGroup
		var sequences [count]uint64
		for i := range count {
			wg.Go(func() {
				r := testListReceipt("alpha")
				r.TransportSequence = uint64(i + 1)
				seq, err := p.MarkListRequested(r)
				if err != nil {
					t.Errorf("receipt %d: %v", i, err)
				}
				sequences[i] = seq
			})
		}
		wg.Wait()
		for i := range count {
			event := nextHostedEvent(t, p, HostedListRequested, uint64(i+1))
			if event.TransportSequence == 0 || event.TransportSequence > count ||
				sequences[event.TransportSequence-1] != event.Sequence {
				t.Fatalf("acknowledgment does not match %#v", event)
			}
		}
		p.Close()
		if _, ok := <-events; ok {
			t.Fatal("event stream stayed open after close")
		}
	})
}

func TestHostedProvenanceAttribution(t *testing.T) {
	t.Parallel()
	t.Run("Should apply startup reports in observation order and separate delivery from attribution", func(t *testing.T) {
		t.Parallel()
		p := newProvenance(t, "heygen")
		call := codexListCall("heygen")
		r := testListReceipt("heygen")
		p.MarkStartupReport(1, "heygen", false, "unavailable")
		acknowledgeList(t, p, r)
		if !p.Attribute(call, nil).Hosted {
			t.Fatal("later list did not restore attribution")
		}
		p.MarkStartupReport(1, "heygen", false, "failed")
		if p.Attribute(call, nil).Hosted {
			t.Fatal("later failure kept attribution")
		}
		r.TransportSequence++
		acknowledgeList(t, p, r)
		if !p.Attribute(call, nil).Hosted {
			t.Fatal("retry did not restore attribution")
		}
		if _, err := p.MarkDelivered(r); err != nil {
			t.Fatal(err)
		}
		nextHostedEvent(t, p, HostedStartupReport, 1)
		nextHostedEvent(t, p, HostedListRequested, 2)
		nextHostedEvent(t, p, HostedStartupReport, 3)
		nextHostedEvent(t, p, HostedListRequested, 4)
		nextHostedEvent(t, p, HostedDelivered, 5)
		p.MarkStartupReport(1, "heygen", true, "already configured")
		acknowledgeList(t, p, r)
		if p.Attribute(call, nil).Hosted {
			t.Fatal("later list erased the skip")
		}
	})
	t.Run("Should require dynamic Claude permission evidence and only remove attribution", func(t *testing.T) {
		t.Parallel()
		p := newProvenance(t, "alpha")
		call := ProviderToolCall{Provider: "claude", Name: "mcp__alpha__list", LaunchGeneration: 1, ToolCallID: "one"}
		dynamic := &PermissionEvidence{ServerName: "alpha", Source: "dynamic"}
		if p.Attribute(call, nil).Hosted {
			t.Fatal("call before list received attribution")
		}
		acknowledgeList(t, p, testListReceipt("alpha"))
		if p.Attribute(call, dynamic).Hosted {
			t.Fatal("later permission upgraded the original stamp")
		}
		call.ToolCallID = "two"
		if !p.Attribute(call, nil).Hosted || !p.Attribute(call, dynamic).Hosted {
			t.Fatal("dynamic Claude source lost attribution")
		}
		local := &PermissionEvidence{ServerName: "alpha", Source: "user"}
		if p.Attribute(call, local).Hosted || p.Attribute(call, nil).Hosted {
			t.Fatal("permission did not remove the stamp")
		}
		call.ToolCallID = "three"
		if p.Attribute(call, &PermissionEvidence{ServerName: "other", Source: "dynamic"}).Hosted {
			t.Fatal("cross-source permission received attribution")
		}
	})
	t.Run("Should use the Codex structured pair and preserve the inner call for an ID-only update", func(t *testing.T) {
		t.Parallel()
		p := newProvenance(t, toolmeta.HostedServerName)
		acknowledgeList(t, p, testListReceipt(toolmeta.HostedServerName))
		call := ProviderToolCall{
			Provider: "codex", LaunchGeneration: 1, Name: "mcp__compozy-hosted-tools__compozy__skill_view",
		}
		if p.Attribute(call, nil).Hosted {
			t.Fatal("trusted a Codex title")
		}
		call.RawInput = map[string]any{"server": toolmeta.HostedServerName, "tool": "compozy__skill_view"}
		if got := p.Attribute(call, nil); !got.Hosted || got.ToolID != "compozy__skill_view" {
			t.Fatalf("direct = %#v", got)
		}
		call.ToolCallID = "router"
		call.RawInput = map[string]any{
			"server": toolmeta.HostedServerName, "tool": "compozy__tool_call",
			"arguments": map[string]any{"tool_id": "ext__abc__read", "arguments": map[string]any{"x": 1}},
		}
		got := p.Attribute(call, nil)
		if !got.Hosted || got.ToolID != "ext__abc__read" || string(got.Arguments) != "{\"x\":1}" {
			t.Fatalf("routed = %#v", got)
		}
		got.Arguments[0] = '!'
		call.Name = ""
		call.RawInput = nil
		if got = p.Attribute(call, &PermissionEvidence{}); !got.Hosted || string(got.Arguments) != "{\"x\":1}" {
			t.Fatalf("permission = %#v", got)
		}
		p.MarkReleased(1, "bind-"+toolmeta.HostedServerName)
		if !p.Attribute(call, nil).Hosted || p.Attribute(call, &PermissionEvidence{}).Hosted {
			t.Fatal("result and permission did not respect the original binding")
		}
		p.ForgetCall(1, call.ToolCallID)
		if got = p.Attribute(call, nil); got.ToolID != "" {
			t.Fatalf("retired call = %#v", got)
		}
	})
}
