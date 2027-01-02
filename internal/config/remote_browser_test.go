package config

import (
	"errors"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/remoteproto"
)

func TestBrowserRemoteScopeCeiling(t *testing.T) {
	t.Parallel()
	t.Run("Should retain an explicit remote ceiling verbatim [UT-047]", func(t *testing.T) {
		t.Parallel()
		cfg := DefaultWithHome(HomePaths{})
		if !slices.Equal(cfg.Remote.MaxScopes, remoteproto.DefaultScopesFor(remoteproto.DeviceKindDesktop, true)) {
			t.Fatalf("default ceiling = %v", cfg.Remote.MaxScopes)
		}
		overlay, err := loadConfigOverlayBytes(
			[]byte(`remote.max_scopes=["sessions:operate","browsers:read"]`),
			"user.toml",
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := overlay.Apply(&cfg); err != nil {
			t.Fatal(err)
		}
		if err := cfg.Remote.Validate(); err != nil ||
			!slices.Equal(
				cfg.Remote.MaxScopes,
				[]remoteproto.Scope{remoteproto.ScopeSessions, remoteproto.ScopeBrowserR},
			) {
			t.Fatalf("explicit ceiling = %v, error = %v", cfg.Remote.MaxScopes, err)
		}
	})
}

func TestRemotePushConfig(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, overlay string
		want          RemotePushConfig
		invalid       bool
	}{
		{name: "Should disable agent notices alone", overlay: `remote.push.notices=false`,
			want: RemotePushConfig{Enabled: true, Preview: PushPreviewFull}},
		{name: "Should send full previews by default", want: RemotePushConfig{Enabled: true, Preview: PushPreviewFull}},
		{name: "Should change one key and keep the other", overlay: `remote.push.preview="title"`,
			want: RemotePushConfig{Enabled: true, Preview: PushPreviewTitle}},
		{name: "Should turn push off and keep the preview", overlay: `remote.push.enabled=false`,
			want: RemotePushConfig{Preview: PushPreviewFull}},
		{name: "Should reject an unknown preview by path [UT-079]", overlay: `remote.push.preview="everything"`,
			want: RemotePushConfig{Enabled: true, Preview: "everything"}, invalid: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := DefaultWithHome(HomePaths{})
			overlay, err := loadConfigOverlayBytes([]byte(tt.overlay), "user.toml")
			if err != nil {
				t.Fatal(err)
			}
			if err := overlay.Apply(&cfg); err != nil {
				t.Fatal(err)
			}
			tt.want.ReminderDelays = []string{"15m", "4h"}
			tt.want.Notices = tt.overlay != "remote.push.notices=false"
			tt.want.QuietHours = "22:00-08:00"
			if got := cfg.Remote.Push; got.Enabled != tt.want.Enabled || got.Preview != tt.want.Preview ||
				got.Notices != tt.want.Notices || got.QuietHours != tt.want.QuietHours ||
				!slices.Equal(got.ReminderDelays, tt.want.ReminderDelays) {
				t.Fatalf("push config = %+v, want %+v", cfg.Remote.Push, tt.want)
			}
			err = cfg.Remote.Validate()
			if !tt.invalid {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if failure, ok := errors.AsType[ValidationError](err); !ok || failure.Path != "remote.push.preview" {
				t.Fatalf("Validate() = %v, want an error at remote.push.preview", err)
			}
		})
	}
}

func TestRemoteReminderConfig(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, settings, path string
	}{
		{"Should disable both reminders and quiet hours", `reminder_delays=[]
quiet_hours=""`, ""},
		{"Should limit reminders to two", `reminder_delays=["1m","2m","3m"]`, "remote.push.reminder_delays"},
		{"Should reject repeated delays", `reminder_delays=["1m","60s"]`, "remote.push.reminder_delays"},
		{"Should reject invalid times", `quiet_hours="22:00-24:00"`, "remote.push.quiet_hours"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := DefaultWithHome(HomePaths{})
			overlay, err := loadConfigOverlayBytes([]byte("[remote.push]\n"+tc.settings), "user.toml")
			if err != nil {
				t.Fatal(err)
			}
			if err := overlay.Apply(&cfg); err != nil {
				t.Fatal(err)
			}
			err = cfg.Remote.Validate()
			if tc.path == "" {
				if err != nil || len(cfg.Remote.Push.ReminderDelays) != 0 || cfg.Remote.Push.QuietHours != "" {
					t.Fatalf("push = %+v, error = %v", cfg.Remote.Push, err)
				}
				return
			}
			if failure, ok := errors.AsType[ValidationError](err); !ok || failure.Path != tc.path {
				t.Fatalf("Validate() = %v, want error at %s", err, tc.path)
			}
		})
	}
}
