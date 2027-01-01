//go:build mage

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
)

const compozyModulePath = "github.com/compozy/compozy/"

type directImportBoundary struct {
	importer string
	imported string
}

func directImportBoundaries() []directImportBoundary {
	forbidden := []directImportBoundary{
		{"internal/providerproxy", "internal/daemon"},
		{"internal/providerproxy", "internal/api/core"},
		{"internal/providerproxy", "internal/api/httpapi"},
		{"internal/providerproxy", "internal/api/udsapi"},
		{"internal/providerproxy", "internal/cli"},
		{"internal/providerproxy", "internal/session"},
		{"internal/providerproxy", "internal/acp"},
		{"internal/providerproxy", "internal/providerusage"},
		{"internal/providerproxy", "internal/providers"},
		{"internal/providerproxy", "internal/store"},
		{"internal/providerproxy", "internal/vault"},

		{"internal/testutil/reviewscore", "internal/daemon"},
		{"internal/testutil/reviewscore", "internal/api/core"},
		{"internal/testutil/reviewscore", "internal/api/httpapi"},
		{"internal/testutil/reviewscore", "internal/api/udsapi"},
		{"internal/testutil/reviewscore", "internal/cli"},
		{"internal/api/requestorigin", "internal/api/core"},
		{"internal/api/requestorigin", "internal/api/httpapi"},
		{"internal/config", "internal/daemon"},
		{"internal/acp", "internal/daemon"},
		{"internal/session", "internal/daemon"},
		{"internal/store", "internal/daemon"},
		{"internal/observe", "internal/daemon"},
		{"internal/events", "internal/daemon"},
		{"internal/doctor", "internal/daemon"},
		{"internal/providers", "internal/daemon"},
		{"internal/loop", "internal/daemon"},
		{"internal/diagnosticcontract", "internal/daemon"},
		{"internal/config", "internal/api/httpapi"},
		{"internal/acp", "internal/api/httpapi"},
		{"internal/session", "internal/api/httpapi"},
		{"internal/store", "internal/api/httpapi"},
		{"internal/observe", "internal/api/httpapi"},
		{"internal/events", "internal/api/httpapi"},
		{"internal/doctor", "internal/api/httpapi"},
		{"internal/providers", "internal/api/httpapi"},
		{"internal/loop", "internal/api/httpapi"},
		{"internal/diagnosticcontract", "internal/api/httpapi"},
		{"internal/config", "internal/api/udsapi"},
		{"internal/acp", "internal/api/udsapi"},
		{"internal/session", "internal/api/udsapi"},
		{"internal/store", "internal/api/udsapi"},
		{"internal/observe", "internal/api/udsapi"},
		{"internal/events", "internal/api/udsapi"},
		{"internal/doctor", "internal/api/udsapi"},
		{"internal/providers", "internal/api/udsapi"},
		{"internal/loop", "internal/api/udsapi"},
		{"internal/diagnosticcontract", "internal/api/udsapi"},
		{"internal/config", "internal/cli"},
		{"internal/acp", "internal/cli"},
		{"internal/session", "internal/cli"},
		{"internal/store", "internal/cli"},
		{"internal/observe", "internal/cli"},
		{"internal/events", "internal/cli"},
		{"internal/doctor", "internal/cli"},
		{"internal/providers", "internal/cli"},
		{"internal/loop", "internal/cli"},
		{"internal/diagnosticcontract", "internal/cli"},
		{"internal/session", "internal/sessionsearch"},
		{"internal/sessionsearch", "internal/session"},
		{"internal/sessionsearch", "internal/daemon"},
		{"internal/sessionsearch", "internal/api/httpapi"},
		{"internal/sessionsearch", "internal/api/udsapi"},
		{"internal/sessionsearch", "internal/cli"},
		{"internal/providers", "internal/session"},
		{"internal/providers", "internal/acp"},
		{"internal/providers", "internal/api/core"},
		{"internal/api/contract", "internal/daemon"},
		{"internal/api/contract", "internal/api/httpapi"},
		{"internal/api/contract", "internal/api/udsapi"},
		{"internal/api/contract", "internal/cli"},
		{"internal/diagnosticcontract", "internal/api/contract"},
		{"internal/diagnosticcontract", "internal/api/core"},
		{"internal/events", "internal/api/contract"},
		{"internal/events", "internal/api/core"},
		{"internal/loop", "internal/api/contract"},
		{"internal/loop", "internal/api/core"},
		{"internal/loop", "internal/loop/goal"},
		{"internal/automation", "internal/loop"},
		{"internal/automation", "internal/loop/dsl"},
		{"internal/api/core", "internal/daemon"},
		{"internal/api/core", "internal/api/httpapi"},
		{"internal/api/core", "internal/api/udsapi"},
		{"internal/api/core", "internal/cli"},
		{"internal/api/httpapi", "internal/daemon"},
		{"internal/api/httpapi", "internal/api/udsapi"},
		{"internal/api/httpapi", "internal/cli"},
		{"internal/api/udsapi", "internal/daemon"},
		{"internal/api/udsapi", "internal/api/httpapi"},
		{"internal/api/udsapi", "internal/cli"},
		{"internal/acpadapter", "internal/acp"},
		{"internal/acpadapter", "internal/api/contract"},
		{"internal/acpadapter", "internal/api/core"},
		{"internal/acpadapter", "internal/cli"},
		{"internal/acpadapter", "internal/daemon"},
		{"internal/acpadapter", "internal/session"},
		{"internal/contentscan", "internal/daemon"},
		{"internal/contentscan", "internal/session"},
		{"internal/contentscan", "internal/tools"},
		{"internal/contentscan", "internal/heartbeat"},
		{"internal/contentscan", "internal/api/contract"},
		{"internal/contentscan", "internal/api/core"},
		{"internal/contentscan", "internal/api/httpapi"},
		{"internal/contentscan", "internal/api/udsapi"},
		{"internal/contentscan", "internal/cli"},
		{"internal/contentscan", "internal/store"},
		{"internal/contentscan", "internal/store/globaldb"},
		{"internal/operations", "internal/daemon"},
		{"internal/operations", "internal/session"},
		{"internal/operations", "internal/store"},
		{"internal/operations", "internal/store/globaldb"},
		{"internal/operations", "internal/store/sessiondb"},
		{"internal/operations", "internal/store/workspacedb"},
		{"internal/operations", "internal/api/contract"},
		{"internal/operations", "internal/api/core"},
		{"internal/operations", "internal/api/httpapi"},
		{"internal/operations", "internal/api/udsapi"},
		{"internal/operations", "internal/cli"},
		{"internal/operations", "internal/tools"},
		{"internal/actiongate", "internal/daemon"},
		{"internal/actiongate", "internal/session"},
		{"internal/actiongate", "internal/store"},
		{"internal/actiongate", "internal/store/globaldb"},
		{"internal/actiongate", "internal/store/sessiondb"},
		{"internal/actiongate", "internal/store/workspacedb"},
		{"internal/actiongate", "internal/api/contract"},
		{"internal/actiongate", "internal/api/core"},
		{"internal/actiongate", "internal/api/httpapi"},
		{"internal/actiongate", "internal/api/udsapi"},
		{"internal/actiongate", "internal/cli"},
		{"internal/followups", "internal/daemon"},
		{"internal/followups", "internal/session"},
		{"internal/followups", "internal/api/contract"},
		{"internal/followups", "internal/api/core"},
		{"internal/followups", "internal/api/httpapi"},
		{"internal/followups", "internal/api/udsapi"},
		{"internal/followups", "internal/cli"},
		{"internal/followups", "internal/store"},
		{"internal/followups", "internal/store/globaldb"},
		{"internal/firsttask", "internal/daemon"},
		{"internal/firsttask", "internal/session"},
		{"internal/firsttask", "internal/api/contract"},
		{"internal/firsttask", "internal/api/core"},
		{"internal/firsttask", "internal/api/httpapi"},
		{"internal/firsttask", "internal/api/udsapi"},
		{"internal/firsttask", "internal/cli"},
		{"internal/firsttask", "internal/store/globaldb"},
		{"internal/backgroundmodel", "internal/daemon"},
		{"internal/backgroundmodel", "internal/session"},
		{"internal/backgroundmodel", "internal/api/contract"},
		{"internal/backgroundmodel", "internal/api/core"},
		{"internal/backgroundmodel", "internal/api/httpapi"},
		{"internal/backgroundmodel", "internal/api/udsapi"},
		{"internal/backgroundmodel", "internal/cli"},
		{"internal/modelcatalog", "internal/daemon"},
		{"internal/modelcatalog", "internal/api/contract"},
		{"internal/modelcatalog", "internal/api/core"},
		{"internal/modelcatalog", "internal/api/httpapi"},
		{"internal/modelcatalog", "internal/api/udsapi"},
		{"internal/modelcatalog", "internal/cli"},
		{"internal/marketplace", "internal/daemon"},
		{"internal/marketplace", "internal/api/contract"},
		{"internal/marketplace", "internal/api/core"},
		{"internal/marketplace", "internal/api/httpapi"},
		{"internal/marketplace", "internal/api/udsapi"},
		{"internal/marketplace", "internal/cli"},
		{"internal/marketplace", "internal/skills"},
		{"internal/marketplace", "internal/extension"},
		{"internal/marketplace", "internal/settings"},
		{"internal/marketplace", "internal/mcp"},
		{"internal/terminal", "internal/profile"},
		{"internal/store/sessionrows", "internal/session"},
		{"internal/store/sessionrows", "internal/store/globaldb"},
		{"internal/store/workspacedb", "internal/daemon"},
		{"internal/store/workspacedb", "internal/api/httpapi"},
		{"internal/store/workspacedb", "internal/api/udsapi"},
		{"internal/store/workspacedb", "internal/cli"},
		{"internal/workspaceaccess", "internal/daemon"},
		{"internal/workspaceaccess", "internal/api/httpapi"},
		{"internal/workspaceaccess", "internal/api/udsapi"},
		{"internal/workspaceaccess", "internal/cli"},
		{"internal/profile", "internal/daemon"},
		{"internal/profile", "internal/cli"},
		{"internal/profile", "internal/session"},
		{"internal/profile", "internal/workspace"},
		{"internal/profile", "internal/extension"},
		{"internal/extension", "internal/daemon"},
		{"internal/extension", "internal/cli"},
		{"internal/extension", "internal/api/core"},
		{"internal/extension", "internal/api/httpapi"},
		{"internal/extension", "internal/api/udsapi"},
	}
	return appendRuntimeDomainImportBoundaries(forbidden)
}

// Boundaries verifies direct package rules, strict leaf imports, and dependency closures.
func Boundaries(ctx context.Context) error {
	forbidden := directImportBoundaries()

	violations := 0
	for _, rule := range forbidden {
		importerDir := rule.importer
		if _, err := os.Stat(importerDir); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("inspect boundary importer %q: %w", importerDir, err)
		}
		importPath := "github.com/compozy/compozy/" + rule.imported
		files, err := filesImporting(importerDir, importPath)
		if err != nil {
			return fmt.Errorf("check whether %q imports %q: %w", importerDir, importPath, err)
		}
		if len(files) > 0 {
			fmt.Printf("VIOLATION: %s imports %s\n", rule.importer, rule.imported)
			for _, file := range files {
				fmt.Printf("  %s\n", file)
			}
			violations++
		}
	}

	prefixForbidden := []struct {
		importer string
		imported string
	}{
		{"internal/worktree", "internal/session"},
		{"internal/worktree", "internal/loop"},
		{"internal/worktree", "internal/workspace"},
		{"internal/worktree", "internal/daemon"},
		{"internal/worktree", "internal/api"},
		{"internal/worktree", "internal/cli"},
		{"internal/profile", "internal/api"},
		{"internal/apptoken", "internal/daemon"},
		{"internal/apptoken", "internal/api"},
		{"internal/apptoken", "internal/cli"},
		{"internal/ingress", "internal/daemon"},
		{"internal/ingress", "internal/api"},
		{"internal/ingress", "internal/cli"},
		{"internal/remotehost", "internal/daemon"},
		{"internal/remotehost", "internal/api"},
		{"internal/remotehost", "internal/cli"},
		{"internal/remotehost", "internal/store/globaldb"},
		{"internal/cloudclient", "internal/remotehost"},
		{"internal/computers", "internal/remotehost"},
		{"internal/computers", "internal/daemon"},
		{"internal/computers", "internal/api"},
		{"internal/computers", "internal/cli"},
		{"internal/computers", "internal/store/globaldb"},
		{"internal/remotehost", "internal/computers"},
		{"internal/mobilepush", "internal/daemon"},
		{"internal/mobilepush", "internal/api"},
		{"internal/mobilepush", "internal/cli"},
		{"internal/mobilepush", "internal/remotehost"},
		{"internal/mobilepush", "internal/cloudclient"},
		{"internal/mobilepush", "internal/session"},
		{"internal/mobilepush", "internal/store/globaldb"},
		{"internal/session", "internal/mobilepush"},
		// Remote device attribution reaches session through context, never through remotehost.
		{"internal/session", "internal/remotehost"},
		{"internal/store/globaldb", "internal/computers"},
		{"internal/store/sessionrows", "internal/session"},
		{"internal/store/sessionrows", "internal/store/globaldb"},
		{"internal/mcp", "internal/components"},
	}
	for _, rule := range prefixForbidden {
		importerDir := rule.importer
		if _, err := os.Stat(importerDir); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("inspect boundary importer %q: %w", importerDir, err)
		}
		importPath := "github.com/compozy/compozy/" + rule.imported
		files, err := filesImportingPrefix(importerDir, importPath)
		if err != nil {
			return fmt.Errorf("check whether %q imports %q or a subpackage: %w", importerDir, importPath, err)
		}
		if len(files) == 0 {
			continue
		}
		fmt.Printf("VIOLATION: %s imports %s or a subpackage\n", rule.importer, rule.imported)
		for _, file := range files {
			fmt.Printf("  %s\n", file)
		}
		violations++
	}

	leafRules := []struct {
		importer      string
		allowed       map[string]struct{}
		allowedByFile map[string]string
	}{
		{
			importer: "extensions/swarm",
			allowed: map[string]struct{}{
				compozyModulePath + "extensions/swarm":            {}, // manifest generator
				compozyModulePath + "internal/config":             {},
				compozyModulePath + "internal/extension/contract": {},
				compozyModulePath + "sdk/go":                      {},
				compozyModulePath + "sdk/go/contracts":            {},
				compozyModulePath + "sdk/go/panel":                {},
				"github.com/pressly/goose/v3":                     {},
				"modernc.org/sqlite":                              {},
				"golang.org/x/image/draw":                         {},
				"golang.org/x/image/riff":                         {},
				"golang.org/x/image/webp":                         {},
			},
			allowedByFile: map[string]string{
				"embed.go":    compozyModulePath + "internal/extension",       // bundled enrollment only
				"captures.go": compozyModulePath + "internal/extensionassets", // shared asset validation and storage
			},
		},
		{importer: "internal/heartbeat/source", allowed: map[string]struct{}{
			"github.com/compozy/compozy/internal/diagnostics": {},
			"github.com/compozy/compozy/internal/fileutil":    {},
			"github.com/compozy/compozy/internal/procutil":    {},
		}},
		{importer: "internal/runtimemcp", allowed: map[string]struct{}{
			"github.com/Masterminds/semver/v3":                     {},
			"github.com/compozy/compozy/internal/config":           {},
			"github.com/compozy/compozy/internal/definitiondigest": {},
			"github.com/compozy/compozy/internal/providerenv":      {},
			"github.com/compozy/compozy/internal/filesnap":         {},
			"github.com/compozy/compozy/internal/fileutil":         {},
			"github.com/compozy/compozy/internal/mcppolicy":        {},
			"github.com/kballard/go-shellquote":                    {},
			"github.com/pelletier/go-toml/v2":                      {},
		}},
		{importer: "internal/cases", allowed: map[string]struct{}{
			"github.com/compozy/compozy/internal/listcursor": {},
			"github.com/compozy/compozy/internal/telemetry":  {},
		}},
		{importer: "internal/actor", allowed: map[string]struct{}{}},
		{importer: "internal/loop/execution", allowed: map[string]struct{}{
			"github.com/compozy/compozy/internal/actor":     {},
			"github.com/compozy/compozy/internal/admission": {},
			"github.com/compozy/compozy/internal/hooks":     {},
		}},
		{importer: "internal/retired", allowed: map[string]struct{}{}},
		{importer: "internal/redact", allowed: map[string]struct{}{
			"github.com/compozy/compozy/internal/actor": {},
		}},
		{importer: "internal/extensionprotocol", allowed: map[string]struct{}{}},
		{importer: "internal/tools/toolcatalog", allowed: map[string]struct{}{
			compozyModulePath + "internal/redact": {},
		}},
		{importer: "internal/transcript/historycache", allowed: map[string]struct{}{
			compozyModulePath + "internal/transcript": {},
		}},
		{importer: "internal/transcriptblock", allowed: map[string]struct{}{}},
		{importer: "internal/mcppolicy", allowed: map[string]struct{}{}},
		{
			importer: "internal/extension/agentplugin",
			allowed: map[string]struct{}{
				"github.com/compozy/compozy/internal/fileutil":    {},
				"github.com/compozy/compozy/internal/frontmatter": {},
				"github.com/compozy/compozy/internal/mcppolicy":   {},
			},
		},
		{importer: "internal/workspaceaccess", allowed: map[string]struct{}{}},
		{importer: "internal/mention", allowed: map[string]struct{}{}},
		{importer: "internal/searchtext", allowed: map[string]struct{}{
			"golang.org/x/text/unicode/norm": {},
		}},
		{
			importer: "internal/dirpublish",
			allowed: map[string]struct{}{
				"github.com/compozy/compozy/internal/fileutil": {},
			},
		},
		{
			importer: "internal/workspacefiles",
			allowed: map[string]struct{}{
				"github.com/compozy/compozy/internal/fileutil": {},
			},
		},
		{
			importer: "internal/codegen/sdkgo",
			allowed: map[string]struct{}{
				"github.com/compozy/compozy/internal/extension/contract": {},
				"github.com/dave/jennifer/jen":                           {},
			},
		},
		{
			importer: "internal/registry/gitsrc",
			allowed: map[string]struct{}{
				"github.com/compozy/compozy/internal/diagnostics":    {},
				"github.com/compozy/compozy/internal/download":       {},
				"github.com/compozy/compozy/internal/fileutil":       {},
				"github.com/compozy/compozy/internal/outboundpolicy": {},
				"github.com/compozy/compozy/internal/procutil":       {},
				"github.com/compozy/compozy/internal/registry":       {},
			},
		},
		{
			importer: "internal/toolmeta",
			allowed: map[string]struct{}{
				"github.com/compozy/compozy/internal/redact": {},
			},
		},
		{
			// The tunnel client is shared by the desktop controller and the gomobile phone bridge.
			importer: "internal/remoteclient",
			allowed: map[string]struct{}{
				"github.com/coder/websocket":                      {},
				"github.com/compozy/compozy/internal/remoteproto": {},
				"github.com/hashicorp/yamux":                      {},
			},
		},
		{
			// gomobile binds this package into the phone app, so its closure stays small.
			importer: "sdk/mobilebridge",
			allowed: map[string]struct{}{
				"github.com/compozy/compozy/internal/remoteclient": {},
				"github.com/compozy/compozy/internal/remoteproto":  {},
			},
		},
	}
	for _, rule := range leafRules {
		files, err := productionFilesImportingOutsideLeaf(rule.importer, rule.allowed, rule.allowedByFile)
		if err != nil {
			return fmt.Errorf("inspect leaf boundary importer %q: %w", rule.importer, err)
		}
		if len(files) == 0 {
			continue
		}
		fmt.Printf("VIOLATION: %s imports a non-leaf dependency\n", rule.importer)
		for _, file := range files {
			fmt.Printf("  %s\n", file)
		}
		violations++
	}

	sdkInternalImports, err := filesImportingPrefix("sdk/go", compozyModulePath+"internal")
	if err != nil {
		return fmt.Errorf("inspect public Go SDK imports: %w", err)
	}
	if len(sdkInternalImports) > 0 {
		fmt.Println("VIOLATION: sdk/go imports daemon internal packages")
		for _, file := range sdkInternalImports {
			fmt.Printf("  %s\n", file)
		}
		violations++
	}

	closureViolations, err := inspectDependencyClosures(
		ctx,
		subprocessDependencyClosureRules,
		listPackageDependencies,
	)
	if err != nil {
		return fmt.Errorf("inspect dependency closures: %w", err)
	}
	for _, violation := range closureViolations {
		fmt.Printf(
			"VIOLATION: %s transitively depends on %s\n",
			violation.root,
			violation.dependency,
		)
		violations++
	}

	cloudViolations, err := cloudBoundaryViolations()
	if err != nil {
		return fmt.Errorf("inspect cloud import boundaries: %w", err)
	}
	for _, violation := range cloudViolations {
		fmt.Printf("VIOLATION: %s\n", violation)
		violations++
	}

	retirementViolations, err := taskRetirementBoundaryViolations(".")
	if err != nil {
		return fmt.Errorf("inspect task retirement boundaries: %w", err)
	}
	for _, violation := range retirementViolations {
		fmt.Printf("VIOLATION: %s\n", violation)
		violations++
	}

	if violations > 0 {
		return fmt.Errorf("found %d boundary violations", violations)
	}
	fmt.Println("OK: all package boundaries respected")
	return nil
}
