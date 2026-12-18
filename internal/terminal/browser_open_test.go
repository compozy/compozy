package terminal

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestTerminalBrowserEnv(t *testing.T) {
	t.Parallel()
	for _, enabled := range []bool{false, true} {
		name := "Should preserve the user's browser by default"
		if enabled {
			name = "Should export one executable wrapper path and unset BROWSER before launch [UT-012]"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			settings := DefaultSettings()
			home := filepath.Join(t.TempDir(), "home with spaces")
			if enabled {
				settings.BrowserOpenHome = home
			}
			var service Service
			spec := ProcSpec{Env: map[string]string{"EDITOR": "vi"}}
			release, err := service.prepareEnvironment(t.Context(), "ws", Actor{}, settings, &spec)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			path := filepath.Join(home, "bin", "compozy-browser-open")
			if !enabled {
				if _, ok := spec.Env["BROWSER"]; ok {
					t.Fatal("BROWSER was set by default")
				}
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("unexpected wrapper: %v", err)
				}
				return
			}
			if spec.Env["BROWSER"] != path || spec.Env["EDITOR"] != "vi" {
				t.Fatalf("environment = %v", spec.Env)
			}
			info, err := os.Stat(path)
			if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o700) {
				t.Fatalf("wrapper = %v, error = %v", info, err)
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "#!/bin/sh\nunset BROWSER\nexec compozy browser open -- \"$1\"\n" {
				t.Fatalf("wrapper = %q, error = %v", data, err)
			}
		})
	}
}
