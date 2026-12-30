package operations

import (
	"bytes"
	"errors"
	"testing"
)

func TestOperationIdentity(t *testing.T) {
	t.Parallel()
	digest := func(owner, tool, server, account, input string) string {
		t.Helper()
		d, err := EffectDigest(owner, tool, server, account, []byte(input))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	const input = `{"to":"jo","meta":{"a":1,"b":2}}`
	same := digest("i", "send", "mail", "user", input)
	if same != digest("i", "send", "mail", "user", `{"meta":{"b":2,"a":1}, "to":"jo"}`) {
		t.Fatal("field order changed the effect")
	}
	for _, d := range []string{digest("j", "send", "mail", "user", input), digest("i", "post", "mail", "user", input), digest("i", "send", "chat", "user", input), digest("i", "send", "mail", "other", input), digest("i", "send", "mail", "user", `{"to":"other"}`)} {
		if same == d {
			t.Fatal("different effects have the same digest")
		}
	}
}

func TestBindKey(t *testing.T) {
	t.Parallel()
	raw := []byte(`{"items":[{"n":9007199254740993}]}`)
	bound, key, err := BindKey(raw, "/items/0/meta/request~1key", "stable")
	if err != nil || key != "stable" ||
		string(bound) != `{"items":[{"meta":{"request/key":"stable"},"n":9007199254740993}]}` ||
		bytes.Equal(bound, raw) {
		t.Fatalf("bound %s key %s: %v", bound, key, err)
	}
	second, key, err := BindKey(bound, "/items/0/meta/request~1key", "different")
	if err != nil || key != "stable" || !bytes.Equal(second, bound) {
		t.Fatalf("replaced an explicit key: %s, %v", second, err)
	}
	for _, path := range []string{"bad", "/items/0/n", "/items/0/n/k", "/items/01/k", "/items/-/k", "/items/1/k"} {
		if _, _, err := BindKey(raw, path, "key"); !errors.Is(err, ErrKey) {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestRepeatableEffect(t *testing.T) {
	t.Parallel()
	for _, tool := range []string{"send", "reply", "post", "publish", "create", "invite", "update_and_send", "send_update", "mcp__mail__send"} {
		if RepeatableUpdate(tool, true) {
			t.Errorf("trusted the hint for %q", tool)
		}
	}
	if !RepeatableUpdate("mcp__mail__update_draft", true) || RepeatableUpdate("update_draft", false) {
		t.Fatal("incorrect update policy")
	}
	for _, op := range []Operation{{RepeatUpdate: true}, {RepeatKey: "stable", KeyPath: "/key"}} {
		op.EffectDigest = "digest"
		for _, state := range []State{Sent, Prepared, Confirmed, Resolved, Failed, Uncertain} {
			prior := op
			prior.State = state
			if op.CanRepeat(prior) != (state == Uncertain) {
				t.Errorf("incorrect repeat for %s", state)
			}
			if (Operation{EffectDigest: "digest"}).CanRepeat(prior) {
				t.Error("accepted changed tool metadata")
			}
		}
	}
}

func TestPartialEffect(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]bool{`{"structured":{"message_id":"442"}}`: true, `{"sent":true}`: true, `{"step":{"status":"sent"}}`: true, `{"sent":false}`: false, `{"error":"invalid recipient"}`: false, `{"message_id":""}`: false} {
		if PartialEffect([]byte(raw)) != want {
			t.Errorf("incorrect decision for %s", raw)
		}
	}
}
