package acpadapter

import (
	"slices"
	"testing"
	"time"
)

func TestCandidates(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	at := func(version string, age time.Duration) release {
		return release{version: version, publishedAt: now.Add(-age)}
	}
	day := 24 * time.Hour
	daily := []release{at("1.4.0", time.Hour), at("1.3.0", 25*time.Hour), at("1.2.0", 49*time.Hour)}

	tests := []struct {
		name     string
		rec      record
		releases []release
		baseline string
		minAge   time.Duration
		want     []string
	}{
		{
			name: "Should offer the newest old enough release when the author publishes each day",
			rec:  record{Active: "1.1.0"}, releases: daily, baseline: "1.0.0", minAge: day,
			want: []string{"1.3.0", "1.2.0"},
		},
		{
			name: "Should offer a new release when the user asks",
			rec:  record{Active: "1.1.0"}, releases: daily, baseline: "1.0.0",
			want: []string{"1.4.0", "1.3.0", "1.2.0"},
		},
		{
			name: "Should never offer an older version",
			rec:  record{Active: "2.0.0"}, releases: daily, baseline: "1.0.0", minAge: day,
		},
		{
			name: "Should offer the baseline of a newer CompozyOS release without a registry answer",
			rec:  record{Active: "1.1.0"}, baseline: "1.5.0", minAge: day,
			want: []string{"1.5.0"},
		},
		{
			name: "Should ignore a prerelease and a release without a publish time",
			rec:  record{Active: "1.1.0"}, baseline: "1.0.0", minAge: day,
			releases: []release{at("2.0.0-beta.1", 3*day), {version: "1.9.0"}},
		},
		{
			name: "Should ignore a blocked version",
			rec:  record{Active: "1.1.0", Blocked: map[string]Failure{"1.3.0": {}}}, releases: daily,
			baseline: "1.0.0", minAge: day,
			want: []string{"1.2.0"},
		},
		{
			name: "Should stop an automatic update after two attempts",
			rec:  record{Active: "1.1.0", Attempts: map[string]int{"1.3.0": 2, "1.2.0": 1}}, releases: daily,
			baseline: "1.0.0", minAge: day,
			want: []string{"1.2.0"},
		},
		{
			name: "Should let the user ask again after two attempts",
			rec:  record{Active: "1.2.0", Attempts: map[string]int{"1.3.0": 2}}, releases: daily[1:],
			baseline: "1.0.0",
			want:     []string{"1.3.0"},
		},
		{
			name: "Should hold the version that the user rolled back",
			rec:  record{Active: "1.1.0", Rejected: "1.3.0"}, releases: daily, baseline: "1.0.0", minAge: day,
		},
		{
			name: "Should end the hold with a newer release",
			rec:  record{Active: "1.1.0", Rejected: "1.2.0"}, releases: daily, baseline: "1.0.0", minAge: day,
			want: []string{"1.3.0"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.rec.candidates(tc.releases, tc.baseline, now, tc.minAge); !slices.Equal(got, tc.want) {
				t.Fatalf("candidates() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMatch(t *testing.T) {
	t.Parallel()

	const command = "npx -y @agentclientprotocol/claude-agent-acp@latest"
	tests := []struct {
		name    string
		command string
		want    string
	}{
		{name: "Should manage a built-in default", command: command, want: "claude-agent-acp"},
		{
			name:    "Should manage a second account",
			command: "CLAUDE_CONFIG_DIR=/tmp/work " + command,
			want:    "claude-agent-acp",
		},
		{name: "Should manage the shared harness", command: "npx -y pi-acp@latest", want: "pi-acp"},
		{name: "Should keep npx for a pinned version", command: "npx -y @agentclientprotocol/claude-agent-acp@0.70.0"},
		{name: "Should keep npx for an extra argument", command: command + " --terminal-login"},
		{name: "Should keep npx for npm settings", command: "NPM_config_registry=https://npm.example " + command},
		{name: "Should keep npx for Node options", command: "NODE_OPTIONS=--inspect " + command},
		{name: "Should keep npx for a Node path", command: "NODE_PATH=/tmp/modules " + command},
		{name: "Should keep npx for a different PATH", command: "PATH=/tmp/bin " + command},
		{name: "Should keep npx for a different home", command: "HOME=/tmp/home " + command},
		{name: "Should keep npx for a different config directory", command: "XDG_CONFIG_HOME=/tmp/home " + command},
		{name: "Should keep a direct executable", command: "claude-agent-acp"},
		{name: "Should keep an absolute npx", command: "/opt/bin/npx -y pi-acp@latest"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			adapter, _, ok := Match(tc.command)
			if ok != (tc.want != "") || adapter.ID != tc.want {
				t.Fatalf("Match() = %q, %v, want %q", adapter.ID, ok, tc.want)
			}
		})
	}
}
