package credential

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

func TestCredentialUse(t *testing.T) {
	t.Parallel()
	field := FieldID{VaultID: "v", ItemID: "i", FieldID: "password"}
	other := field
	other.FieldID = "user"
	base := func(t *testing.T) Use {
		t.Helper()
		return Use{
			SessionID: "s",
			Kind:      "command",
			Command:   "deploy",
			Cwd:       t.TempDir(),
			Bindings:  []Binding{{Field: field, Env: "TOKEN"}},
		}
	}
	t.Run("Should limit fields and reject conflicting destinations (UT-001)", func(t *testing.T) {
		t.Parallel()
		u := base(t)
		for _, name := range []string{"", "1K", "A-A", "PATH", "HOME", "SHELL", "BROWSER", "LD_PRELOAD", "DYLD_X", "COMPOZY_SESSION_ID"} {
			u.Bindings[0].Env = name
			if _, err := NormalizeUse(u); err == nil {
				t.Errorf("accepted %q", name)
			}
		}
		for _, b := range [][]Binding{nil, {{Field: field, Env: "K"}, {Field: other, Env: "K"}}, {{Field: field, Stdin: true}, {Field: other, Stdin: true}}, {{Field: field, Env: "K", Stdin: true}}, {{Field: field, Prompt: true}}} {
			u.Bindings = b
			if _, err := NormalizeUse(u); err == nil {
				t.Error("accepted invalid bindings")
			}
		}
		for _, visible := range []bool{false, true} {
			cmd := base(t)
			cmd.Visible = visible
			cmd.Bindings = []Binding{{Field: field, Stdin: true}}
			_, err := NormalizeUse(cmd)
			if visible && err != ErrBindingInvalid || !visible && err != nil {
				t.Errorf("stdin with visible=%v: %v", visible, err)
			}
		}
		u.Bindings = nil
		for i := range 9 {
			u.Bindings = append(u.Bindings, Binding{Field: field, Env: string(rune('A' + i))})
			if _, err := NormalizeUse(u); (err == nil) != (i < 8) {
				t.Errorf("wrong result for %d fields", i+1)
			}
		}
		u.Bindings = u.Bindings[:1]
		u.Env = map[string]string{"A": "plain"}
		if _, err := NormalizeUse(u); err == nil {
			t.Error("plain variable collision")
		}
		u.Env = nil
		u.Terminal = "t"
		if _, err := NormalizeUse(u); err == nil {
			t.Error("mixed destinations")
		}
		u.Terminal = ""
		u.Cwd, _ = filepath.EvalSymlinks(u.Cwd)
		u.Args = []string{strings.Repeat("a", 4096-len(u.Command)-len(u.Cwd)-1)}
		if _, err := NormalizeUse(u); err != nil {
			t.Fatal(err)
		}
		u.Args[0] += "a"
		if _, err := NormalizeUse(u); err != ErrCommandTooLong {
			t.Error("command byte limit")
		}
		u.Args = []string{"a\nb"}
		data, err := subject(Request{}, Session{}, u, Prompt{}, RequestInput{Purpose: "x\ty"}, "host", "authority")
		if err != nil || !bytes.Contains(data, []byte(`a\nb`)) || !bytes.Contains(data, []byte(`x\ty`)) {
			t.Error("lost control characters")
		}
	})
	t.Run("Should compare resolved uses and require one covering grant (UT-002)", func(t *testing.T) {
		t.Parallel()
		digest := func(u Use) string {
			t.Helper()
			n, err := NormalizeUse(u)
			if err != nil {
				t.Fatal(err)
			}
			d, err := n.Digest()
			if err != nil {
				t.Fatal(err)
			}
			return d
		}
		u := base(t)
		u.Bindings = append(u.Bindings, Binding{Field: other, Stdin: true})
		hidden := base(t)
		visible := hidden
		visible.Visible = true
		if digest(hidden) == digest(visible) {
			t.Error("visible and hidden commands matched")
		}
		d := digest(u)
		v := u
		v.Args = []string{}
		v.Env = map[string]string{}
		v.Bindings = []Binding{u.Bindings[1], u.Bindings[0]}
		v.Cwd += "/."
		if digest(v) != d {
			t.Fatal("equivalent uses differ")
		}
		for _, change := range []func(*Use){
			func(v *Use) { v.Args = []string{"arg"} }, func(v *Use) { v.Env = map[string]string{"A": "v"} }, func(v *Use) { v.Cwd = t.TempDir() }, func(v *Use) { v.Bindings[0].Env = "NEW" },
		} {
			v = u
			v.Bindings = slices.Clone(u.Bindings)
			change(&v)
			if digest(v) == d {
				t.Error("changed command matched")
			}
		}
		p := Use{
			SessionID: "s",
			Kind:      "prompt",
			Input:     "i",
			Terminal:  "t",
			Bindings:  []Binding{{Field: field, Prompt: true}},
		}
		before := digest(p)
		p.Input = "next"
		if digest(p) == before {
			t.Error("new prompt matched")
		}
		g := Grant{SessionID: "s", State: "active", Scope: "session", GrantID: "first", Fields: []Field{{ID: field}}}
		h := g
		h.Fields = []Field{{ID: other}}
		if _, _, err := selectGrant([]Grant{g, h}, u, d); err == nil {
			t.Fatal("combined grants")
		}
		g.Fields = append(g.Fields, h.Fields...)
		h = g
		h.GrantID = "second"
		once := g
		once.Scope = "once"
		once.UseDigest = d
		once.GrantID = "once"
		got, _, err := selectGrant([]Grant{g, h, once}, u, d)
		if err != nil || got.GrantID != "first" {
			t.Fatal("wrong grant preference")
		}
	})
	t.Run("Should bound the offer and expire unused once grants in one hour (UT-004)", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			limit time.Duration
			want  []int64
		}{{0, nil}, {time.Hour, []int64{3600}}, {7 * time.Hour, []int64{3600, 14400}}, {24 * time.Hour, []int64{3600, 14400, 28800}}} {
			if !slices.Equal(offered(tc.limit), tc.want) {
				t.Error(tc.limit)
			}
		}
		now := time.Unix(100, 0)
		if !newGrant(
			Request{},
			remoteproto.CredentialStatement{Scope: "once"},
			now,
		).ExpiresAt.Equal(
			now.Add(time.Hour),
		) {
			t.Error("once expiry")
		}
	})
}
