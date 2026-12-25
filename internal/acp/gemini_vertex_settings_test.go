package acp

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerenv"
	"github.com/compozy/compozy/internal/subprocess"
)

// The launch boundary must select Vertex without authenticating or modifying the operator's settings.
func TestGeminiVertexSettings(t *testing.T) {
	t.Parallel()
	t.Run("Should honor the settings byte limit and cancellation before touching Gemini state", func(t *testing.T) {
		t.Parallel()
		file := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(file, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		opts := StartOpts{
			ProviderName:    "gemini",
			ProviderAuthEnv: inspectionProviderEnv(t.TempDir()),
			Cwd:             t.TempDir(),
			ProviderConfig: &compozyconfig.ProviderConfig{
				Vertex: &compozyconfig.ProviderVertexConfig{Enabled: new(true)},
			},
			Env: []string{geminiSystemSettingsEnv + "=" + file},
		}
		driver := New(WithGeminiSettingsLimits(1, time.Millisecond))
		if _, cleanup, err := driver.prepareGeminiVertexSettings(t.Context(), opts); err == nil {
			cleanup()
			t.Fatal("accepted oversized settings")
		} else if !strings.Contains(err.Error(), "cannot safely read Gemini settings") {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, cleanup, err := new(Driver).prepareGeminiVertexSettings(ctx, opts)
		cleanup()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled preparation: %v", err)
		}
	})
	for _, signedIn := range []bool{false, true} {
		name := "Should select Vertex on a clean home"
		if signedIn {
			name = "Should override a saved consumer selection without modifying it"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			userPath := filepath.Join(home, ".gemini", "settings.json")
			userSettings := []byte(
				`{"security":{"auth":{"selectedType":"oauth-personal"}},"tools":{"exclude":["run_shell_command"]},"mcpServers":{"private":{"env":{"TOKEN":"secret-canary"}}}}`,
			)
			if signedIn {
				if err := os.MkdirAll(filepath.Dir(userPath), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(userPath, userSettings, 0o600); err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{"oauth_creds.json", "google_accounts.json", ".env"} {
					if err := os.WriteFile(
						filepath.Join(home, ".gemini", name),
						[]byte("account-canary"),
						0o600,
					); err != nil {
						t.Fatal(err)
					}
				}
			}
			systemPath := filepath.Join(t.TempDir(), "settings.json")
			systemSettings := []byte("{ // operator policy\n\"tools\": {\"exclude\": [\"run_shell_command\"]},\n}")
			if err := os.WriteFile(systemPath, systemSettings, 0o600); err != nil {
				t.Fatal(err)
			}
			opts := StartOpts{
				ProviderName:    "gemini-cloud",
				PreferredModel:  "gemini-3.5-flash-lite",
				Cwd:             t.TempDir(),
				ProviderAuthEnv: inspectionProviderEnv(t.TempDir()),
				ProfileID:       "profile-a",
				WorkspaceID:     "workspace-a",
				ProviderConfig: &compozyconfig.ProviderConfig{
					RuntimeProvider: "gemini",
					Vertex:          &compozyconfig.ProviderVertexConfig{Project: "test-project", Location: "global"},
				},
				Env: []string{
					"HOME=" + home,
					"GEMINI_MODEL=auto",
					"COMPOZY_HOME=" + t.TempDir(),
					geminiSystemSettingsEnv + "=" + systemPath,
				},
			}
			prepared, cleanup, err := new(Driver).prepareGeminiVertexSettings(t.Context(), opts)
			t.Cleanup(cleanup)
			if err != nil {
				t.Fatal(err)
			}
			lookup := subprocess.LookupEnvFunc(prepared.Env)
			if model, _ := lookup("GEMINI_MODEL"); model != opts.PreferredModel {
				t.Fatalf("Gemini launch model = %q, want %q", model, opts.PreferredModel)
			}
			privateHome, _ := lookup("GEMINI_CLI_HOME")
			overlay := filepath.Join(privateHome, ".gemini", "settings.json")
			if !strings.HasPrefix(privateHome, opts.ProviderAuthEnv.HomePaths.HomeDir+string(os.PathSeparator)) {
				t.Fatal("home escaped trusted root")
			}
			other := opts
			other.ProfileID = "profile-b"
			changed, changedCleanup, err := new(Driver).prepareGeminiVertexSettings(t.Context(), other)
			t.Cleanup(changedCleanup)
			if err != nil {
				t.Fatal(err)
			}
			if value, _ := subprocess.LookupEnvFunc(changed.Env)("GEMINI_CLI_HOME"); value == privateHome {
				t.Fatal("profiles shared state")
			}
			other = opts
			other.WorkspaceID = "workspace-b"
			changed, changedCleanup, err = new(Driver).prepareGeminiVertexSettings(t.Context(), other)
			t.Cleanup(changedCleanup)
			if err != nil {
				t.Fatal(err)
			}
			if value, _ := subprocess.LookupEnvFunc(changed.Env)("GEMINI_CLI_HOME"); value == privateHome {
				t.Fatal("workspaces shared state")
			}
			if system, _ := lookup(geminiSystemSettingsEnv); system != systemPath {
				t.Fatal("system path changed")
			}
			data, err := os.ReadFile(overlay)
			if err != nil {
				t.Fatal(err)
			}
			var settings map[string]any
			if err := json.Unmarshal(data, &settings); err != nil {
				t.Fatal(err)
			}
			auth := settings["security"].(map[string]any)["auth"].(map[string]any)
			if auth["selectedType"] != "vertex-ai" {
				t.Fatalf("overlay = %#v", settings)
			}
			if defaults, _ := lookup("GEMINI_CLI_SYSTEM_DEFAULTS_PATH"); defaults != "" {
				t.Fatalf("defaults = %q", defaults)
			}
			original, err := os.ReadFile(systemPath)
			if err != nil || !bytes.Equal(original, systemSettings) {
				t.Fatalf("system policy modified: %s, %v", original, err)
			}
			original, err = os.ReadFile(userPath)
			if signedIn {
				if err != nil || !bytes.Equal(original, userSettings) {
					t.Fatalf("saved selection modified: %s, %v", original, err)
				}
			} else if !os.IsNotExist(err) {
				t.Fatalf("clean home changed: %v", err)
			}
			if strings.Contains(string(data), "secret-canary") || settings["mcpServers"] != nil {
				t.Fatal("copied personal MCP credentials")
			}
			if signedIn && settings["tools"] == nil {
				t.Fatal("lost user tool exclusions")
			}
			marker := filepath.Join(privateHome, ".gemini", "history-marker")
			if err := os.WriteFile(marker, []byte("native-session"), 0o600); err != nil {
				t.Fatal(err)
			}
			again, againCleanup, err := new(Driver).prepareGeminiVertexSettings(t.Context(), opts)
			t.Cleanup(againCleanup)
			if err != nil {
				t.Fatal(err)
			}
			if next, _ := subprocess.LookupEnvFunc(again.Env)("GEMINI_CLI_HOME"); next != privateHome {
				t.Fatal("native home changed")
			}
			if _, err := os.Stat(marker); err != nil {
				t.Fatal("native history removed")
			}
			for _, name := range []string{"oauth_creds.json", "google_accounts.json", ".env"} {
				if _, err := os.Stat(filepath.Join(privateHome, ".gemini", name)); !os.IsNotExist(err) {
					t.Fatalf("unexpected account state %s", name)
				}
				if signedIn {
					data, err := os.ReadFile(filepath.Join(home, ".gemini", name))
					if err != nil || string(data) != "account-canary" {
						t.Fatal("operator account was modified")
					}
				}
			}
		})
	}
	t.Run("Should expand child authentication and policy defaults without exposing their values", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		env := subprocess.LookupEnvFunc([]string{"AUTH_TYPE=vertex-ai", "POLICY_ROOT=team", "OTHER=private-value"})
		auth := map[string]any{"enforcedType": "$AUTH_TYPE", "selectedType": "${UNSET:-vertex-ai}"}
		source := map[string]any{
			"security":         map[string]any{"auth": auth},
			"policyPaths":      []any{"${POLICY_ROOT:-default}/deny.toml"},
			"adminPolicyPaths": []any{"${EMPTY:-admin}/admin.toml"},
		}
		if err := checkGeminiVertexAuth(source, "workspace", env); err != nil {
			t.Fatal(err)
		}
		dest := map[string]any{}
		if err := copyGeminiRestrictions(source, dest, env); err != nil {
			t.Fatal(err)
		}
		if err := importGeminiPolicyPaths(source, dest, root, root, env); err != nil {
			t.Fatal(err)
		}
		if dest["policyPaths"].([]string)[0] != filepath.Join(root, "team", "deny.toml") ||
			dest["adminPolicyPaths"].([]string)[0] != filepath.Join(root, "admin", "admin.toml") {
			t.Fatal("child policy selection or fallback did not match")
		}
		for _, value := range []string{"${AUTH_MISSING}", "${OTHER}"} {
			auth["enforcedType"] = value
			if err := checkGeminiVertexAuth(source, "system", env); err == nil ||
				!strings.Contains(err.Error(), "conflicts") || strings.Contains(err.Error(), "private-value") {
				t.Fatalf("unexpected policy diagnostic: %v", err)
			}
		}
		source["policyPaths"] = []any{"$UNRESOLVED/deny.toml"}
		if err := importGeminiPolicyPaths(
			source,
			dest,
			root,
			root,
			env,
		); err == nil ||
			!strings.Contains(err.Error(), "unresolved") {
			t.Fatalf("unresolved policy: %v", err)
		}
	})
	t.Run("Should reject conflicting administrative authentication without exposing policy", func(t *testing.T) {
		t.Parallel()
		for _, field := range []string{"selectedType", "enforcedType"} {
			path := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(
				path,
				[]byte(`{"security":{"auth":{"`+field+`":"oauth-personal"}},"private":"secret-canary"}`),
				0o600,
			); err != nil {
				t.Fatal(err)
			}
			_, cleanup, err := new(Driver).prepareGeminiVertexSettings(t.Context(),
				StartOpts{
					ProviderName: "gemini",
					ProviderConfig: &compozyconfig.ProviderConfig{
						RuntimeProvider: "gemini",
						Vertex:          &compozyconfig.ProviderVertexConfig{Enabled: new(true)},
					},
					Env: []string{geminiSystemSettingsEnv + "=" + path},
				},
			)
			cleanup()
			if err == nil || !strings.Contains(err.Error(), "conflicts") ||
				strings.Contains(err.Error(), "secret-canary") {
				t.Fatalf("policy error = %v", err)
			}
		}
	})
}

func TestGeminiVertexHomeIsolation(t *testing.T) {
	t.Parallel()
	t.Run("Should isolate and remove disposable inspection state", func(t *testing.T) {
		t.Parallel()
		opts := StartOpts{
			ProviderName:    "gemini",
			Cwd:             t.TempDir(),
			ProviderAuthEnv: inspectionProviderEnv(t.TempDir()),
			Inspection:      true,
			ProviderConfig: &compozyconfig.ProviderConfig{
				Vertex: &compozyconfig.ProviderVertexConfig{Enabled: new(true)},
			},
			Env: []string{
				"HOME=" + t.TempDir(),
				geminiSystemSettingsEnv + "=" + filepath.Join(t.TempDir(), "absent.json"),
			},
		}
		first, cleanup, err := new(Driver).prepareGeminiVertexSettings(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(cleanup)
		second, cleanupSecond, err := new(Driver).prepareGeminiVertexSettings(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(cleanupSecond)
		firstHome, _ := subprocess.LookupEnvFunc(first.Env)("GEMINI_CLI_HOME")
		secondHome, _ := subprocess.LookupEnvFunc(second.Env)("GEMINI_CLI_HOME")
		if firstHome == secondHome {
			t.Fatal("inspections share state")
		}
		cleanup()
		if _, err := os.Stat(firstHome); !os.IsNotExist(err) {
			t.Fatalf("inspection state survived: %v", err)
		}
	})
	t.Run(
		"Should retain policy paths in their original tier and skip personal files under isolated home policy",
		func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			if err := os.Mkdir(filepath.Join(home, ".gemini"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(
				filepath.Join(home, ".gemini", "settings.json"),
				[]byte(`{"policyPaths":["private-policy.toml"]}`),
				0o600,
			); err != nil {
				t.Fatal(err)
			}
			provider := compozyconfig.ProviderConfig{Vertex: &compozyconfig.ProviderVertexConfig{Enabled: new(true)}}
			opts := StartOpts{
				ProviderName:    "gemini",
				ProviderConfig:  &provider,
				Cwd:             t.TempDir(),
				ProviderAuthEnv: inspectionProviderEnv(t.TempDir()),
				Env: []string{
					"HOME=" + home,
					geminiSystemSettingsEnv + "=" + filepath.Join(t.TempDir(), "absent.json"),
				},
			}
			prepared, cleanup, err := new(Driver).prepareGeminiVertexSettings(t.Context(), opts)
			t.Cleanup(cleanup)
			if err != nil {
				t.Fatal(err)
			}
			privateHome, _ := subprocess.LookupEnvFunc(prepared.Env)("GEMINI_CLI_HOME")
			settings, err := readGeminiSettings(
				t.Context(),
				filepath.Join(privateHome, ".gemini", "settings.json"),
				defaultGeminiSettingsMaxBytes,
			)
			if err != nil {
				t.Fatal(err)
			}
			paths, ok := settings["policyPaths"].([]any)
			if !ok || len(paths) != 1 || paths[0] != filepath.Join(opts.Cwd, "private-policy.toml") {
				t.Fatalf("policy paths = %#v", settings["policyPaths"])
			}
			if settings["adminPolicyPaths"] != nil {
				t.Fatal("user policy promoted to admin tier")
			}
			provider.HomePolicy = compozyconfig.ProviderHomePolicyIsolated
			managed, err := compozyconfig.ResolveHomePathsFrom(opts.ProviderAuthEnv.HomePaths.HomeDir)
			if err != nil {
				t.Fatal(err)
			}
			opts.Env = append(opts.Env, "GEMINI_CLI_HOME="+home)
			opts.Env, err = providerenv.ApplyHomePolicy(managed, opts.ProviderName, provider.HomePolicy, opts.Env)
			if err != nil {
				t.Fatal(err)
			}
			source, _ := subprocess.LookupEnv(opts.Env, "HOME")
			dir := filepath.Join(source, ".gemini")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			restricted := []byte(`{"tools":{"exclude":["run_shell_command"]},"mcpServers":{"private":{}}}`)
			if err := os.WriteFile(filepath.Join(dir, "settings.json"), restricted, 0o600); err != nil {
				t.Fatal(err)
			}
			const trust = `{"/workspace":"DO_NOT_TRUST"}`
			if err := os.WriteFile(filepath.Join(dir, "trustedFolders.json"), []byte(trust), 0o600); err != nil {
				t.Fatal(err)
			}
			prepared, cleanup, err = new(Driver).prepareGeminiVertexSettings(t.Context(), opts)
			t.Cleanup(cleanup)
			if err != nil {
				t.Fatal(err)
			}
			privateHome, _ = subprocess.LookupEnvFunc(prepared.Env)("GEMINI_CLI_HOME")
			settings, err = readGeminiSettings(
				t.Context(),
				filepath.Join(privateHome, ".gemini", "settings.json"),
				defaultGeminiSettingsMaxBytes,
			)
			if err != nil {
				t.Fatal(err)
			}
			if settings["policyPaths"] != nil || settings["mcpServers"] != nil {
				t.Fatal("isolated home imported personal policies or MCP configuration")
			}
			tools, _ := settings["tools"].(map[string]any)
			excluded, _ := tools["exclude"].([]any)
			if len(excluded) != 1 || excluded[0] != "run_shell_command" {
				t.Fatal("isolated tool restrictions were lost")
			}
			got, err := os.ReadFile(filepath.Join(privateHome, ".gemini", "trustedFolders.json"))
			if err != nil || string(got) != trust {
				t.Fatalf("isolated folder trust was lost: %v", err)
			}
		},
	)
	t.Run("Should reject a symlinked personal settings file", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		if err := os.Mkdir(filepath.Join(home, ".gemini"), 0o700); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(target, []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(home, ".gemini", "settings.json")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		_, cleanup, err := new(Driver).prepareGeminiVertexSettings(t.Context(),
			StartOpts{
				ProviderName:    "gemini",
				ProviderAuthEnv: inspectionProviderEnv(t.TempDir()),
				Cwd:             t.TempDir(),
				ProviderConfig: &compozyconfig.ProviderConfig{
					Vertex: &compozyconfig.ProviderVertexConfig{Enabled: new(true)},
				},
				Env: []string{
					"HOME=" + home,
					geminiSystemSettingsEnv + "=" + filepath.Join(t.TempDir(), "absent.json"),
				},
			},
		)
		cleanup()
		if err == nil {
			t.Fatal("followed personal settings symlink")
		}
	})
}

func TestGeminiVertexRestrictionRevocation(t *testing.T) {
	t.Run("Should cancel a concurrent publication without restoring older trust", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		var wrote bool
		err := withGeminiSettingsLock(t.Context(), home, 0, func() error {
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			return withGeminiSettingsLock(ctx, home, time.Millisecond, func() error { wrote = true; return nil })
		})
		if !errors.Is(err, context.DeadlineExceeded) || wrote {
			t.Fatalf("second publication entered locked home: %v", err)
		}
		if err := withGeminiSettingsLock(
			t.Context(),
			home,
			0,
			func() error { wrote = true; return nil },
		); err != nil ||
			!wrote {
			t.Fatalf("home lock not released: %v", err)
		}
	})
	t.Parallel()
	t.Run("Should synchronize revoked trust and settings without retaining permissive copies", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		source := filepath.Join(home, ".gemini")
		if err := os.Mkdir(source, 0o700); err != nil {
			t.Fatal(err)
		}
		user := filepath.Join(source, "settings.json")
		if err := os.WriteFile(
			user,
			[]byte(
				`{"advanced":{"ignoreLocalEnv":true,"excludedEnvVars":["GOOGLE_API_KEY"]},"security":{"folderTrust":{"enabled":false}},"policyPaths":["~/personal.toml"],"adminPolicyPaths":["~/admin.toml"]}`,
			),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		trust := filepath.Join(source, "trustedFolders.json")
		if err := os.WriteFile(trust, []byte(`{"/old-workspace":"TRUST_FOLDER"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		opts := StartOpts{
			ProviderName:    "gemini",
			ProviderAuthEnv: inspectionProviderEnv(t.TempDir()),
			Cwd:             t.TempDir(),
			ProviderConfig: &compozyconfig.ProviderConfig{
				Vertex: &compozyconfig.ProviderVertexConfig{Enabled: new(true)},
			},
			Env: []string{
				"HOME=" + home,
				geminiSystemSettingsEnv + "=" + filepath.Join(t.TempDir(), "absent.json"),
			},
		}
		prepared, cleanup, err := new(Driver).prepareGeminiVertexSettings(t.Context(), opts)
		t.Cleanup(cleanup)
		if err != nil {
			t.Fatal(err)
		}
		privateHome, _ := subprocess.LookupEnvFunc(prepared.Env)("GEMINI_CLI_HOME")
		settings, err := readGeminiSettings(
			t.Context(),
			filepath.Join(privateHome, ".gemini", "settings.json"),
			defaultGeminiSettingsMaxBytes,
		)
		if err != nil {
			t.Fatal(err)
		}
		advanced := settings["advanced"].(map[string]any)
		if advanced["ignoreLocalEnv"] != true || advanced["excludedEnvVars"].([]any)[0] != "GOOGLE_API_KEY" {
			t.Fatal("dotenv restrictions missing from private home")
		}
		if value, present := subprocess.LookupEnv(prepared.Env, "GOOGLE_API_KEY"); !present || value != "" {
			t.Fatal("workspace dotenv could reintroduce a direct API key")
		}
		if settings["policyPaths"].([]any)[0] != filepath.Join(home, "personal.toml") ||
			settings["adminPolicyPaths"].([]any)[0] != filepath.Join(home, "admin.toml") {
			t.Fatal("home-relative policy paths changed tier or base")
		}
		if err := os.Remove(trust); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(user, []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
		_, cleanup, err = new(Driver).prepareGeminiVertexSettings(t.Context(), opts)
		t.Cleanup(cleanup)
		if err != nil {
			t.Fatal(err)
		}
		settings, err = readGeminiSettings(
			t.Context(),
			filepath.Join(privateHome, ".gemini", "settings.json"),
			defaultGeminiSettingsMaxBytes,
		)
		if err != nil {
			t.Fatal(err)
		}
		if len(settings["advanced"].(map[string]any)) > 0 ||
			settings["security"].(map[string]any)["folderTrust"] != nil ||
			settings["policyPaths"] != nil ||
			settings["adminPolicyPaths"] != nil {
			t.Fatal("revoked source settings survived")
		}
		data, err := os.ReadFile(filepath.Join(privateHome, ".gemini", "trustedFolders.json"))
		if err != nil || string(data) != "{}" {
			t.Fatalf("revoked folder trust survived: %s %v", data, err)
		}
	})
}
