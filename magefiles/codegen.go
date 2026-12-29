//go:build mage

package main

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/codegen/storeschema"
)

func Codegen() error {
	ctx := context.Background()
	if err := storeschema.GenerateAtlas(ctx, "."); err != nil {
		return err
	}
	if err := storeschema.GenerateSQLC(ctx, "."); err != nil {
		return err
	}
	if err := runCommandInDir(ctx, ".", "go", "run", "./cmd/compozy-codegen", "host-api"); err != nil {
		return err
	}
	// Bundled manifest generators compile their providers against the Go SDK.
	if err := runCommandInDir(ctx, ".", "go", "run", "./cmd/compozy-codegen", "sdk-contracts-go"); err != nil {
		return fmt.Errorf("generate Go SDK contracts: %w", err)
	}
	if err := runCommandInDir(ctx, ".", "go", "generate", "./extensions/swarm", "./extensions/spec-cycle"); err != nil {
		return err
	}
	if err := OpenDesignGenerate(); err != nil {
		return err
	}
	// Publish browser-wire and terminal-wire in the same transaction as the API contracts.
	if err := runCommandInDir(ctx, ".", "go", "run", "./cmd/compozy-codegen", "all"); err != nil {
		return err
	}
	if err := runCommandInDir(ctx, ".", "go", "run", "./cmd/compozy-codegen", "native-tool-docs"); err != nil {
		return fmt.Errorf("generate native tool documentation: %w", err)
	}
	if err := CLIDocs(); err != nil {
		return err
	}
	if err := SyncFontSizeClasses(); err != nil {
		return err
	}
	if err := SyncLucideIcons(); err != nil {
		return err
	}
	if err := SyncAgentLooks(); err != nil {
		return err
	}
	if err := SyncEmojibase(); err != nil {
		return err
	}
	if err := SyncMCPOAuthPageAssets(); err != nil {
		return err
	}
	if err := SyncMobileTheme(); err != nil {
		return err
	}
	if err := SyncMobileAgentHeads(); err != nil {
		return err
	}
	return SyncDesignMD()
}

func CodegenCheck() error {
	ctx := context.Background()
	if err := DepsCheck(); err != nil {
		return err
	}
	if err := storeschema.CheckAtlas(ctx, "."); err != nil {
		return err
	}
	if err := storeschema.CheckSQLC(ctx, "."); err != nil {
		return err
	}
	if err := checkExtensionManifests(ctx); err != nil {
		return err
	}
	if err := OpenDesignCheck(); err != nil {
		return err
	}
	if err := runCommandInDir(
		context.Background(),
		".",
		"go",
		"run",
		"./cmd/compozy-codegen",
		"host-api",
		"--check",
	); err != nil {
		return err
	}
	// The aggregate check also detects stale browser-wire and terminal-wire outputs.
	if err := runCommandInDir(ctx, ".", "go", "run", "./cmd/compozy-codegen", "check"); err != nil {
		return err
	}
	if err := runCommandInDir(context.Background(), ".", "go", "run", "./cmd/compozy-manifest-check"); err != nil {
		return err
	}
	if err := runCommandInDir(
		ctx,
		".",
		"go",
		"run",
		"./cmd/compozy-codegen",
		"native-tool-docs",
		"--check",
	); err != nil {
		return fmt.Errorf("check native tool documentation: %w", err)
	}
	if err := CLIDocsCheck(); err != nil {
		return err
	}
	if err := MigrationGuideCheck(); err != nil {
		return err
	}
	if err := SyncFontSizeClassesCheck(); err != nil {
		return err
	}
	if err := SyncLucideIconsCheck(); err != nil {
		return err
	}
	if err := SyncAgentLooksCheck(); err != nil {
		return err
	}
	if err := SyncEmojibaseCheck(); err != nil {
		return err
	}
	if err := SyncMCPOAuthPageAssetsCheck(); err != nil {
		return err
	}
	if err := SyncMobileThemeCheck(); err != nil {
		return err
	}
	if err := SyncMobileAgentHeadsCheck(); err != nil {
		return err
	}
	if err := SyncDesignMDCheck(); err != nil {
		return err
	}
	return markCodegenChecked()
}

func checkExtensionManifests(ctx context.Context) error {
	for _, dir := range []string{"extensions/swarm", "extensions/spec-cycle"} {
		if err := runCommandInDir(ctx, dir, "go", "run", "scripts/generate-manifest.go", "--check"); err != nil {
			return fmt.Errorf("check extension manifest in %s: %w", dir, err)
		}
	}
	return nil
}

// OpenDesignGenerate refreshes the bundled extension from its local sources.
func OpenDesignGenerate() error {
	return runCommandInDir(context.Background(), ".", "go", "generate", "./extensions/open-design")
}

// OpenDesignCheck verifies bundled artifacts without modifying the working tree.
func OpenDesignCheck() error {
	if err := runCommandInDir(
		context.Background(), "extensions/open-design", "bun", "scripts/build-lint.ts", "--check",
	); err != nil {
		return err
	}
	return runCommandInDir(
		context.Background(), "extensions/open-design", "go", "run", "scripts/generate-manifest.go", "--check",
	)
}

// MigrationGuideCheck verifies parity between the root and site migration guides.
func MigrationGuideCheck() error {
	if err := runCommandInDir(
		context.Background(),
		".",
		"bash",
		"scripts/verify-migration-guide-parity.sh",
	); err != nil {
		return fmt.Errorf("check migration guide parity: %w", err)
	}
	return nil
}

// SyncFontSizeClasses refreshes the generated tailwind-merge font-size class group.
func SyncFontSizeClasses() error {
	return runCommandInDir(context.Background(), ".", "bun", "run", fontSizeSyncScriptPath, "--write")
}

// SyncFontSizeClassesCheck verifies the generated tailwind-merge font-size class group.
func SyncFontSizeClassesCheck() error {
	return runCommandInDir(context.Background(), ".", "bun", "run", fontSizeSyncScriptPath, "--check")
}

// SyncLucideIcons refreshes the Lucide icon allowlist embedded by internal/profile.
func SyncLucideIcons() error {
	return runCommandInDir(context.Background(), ".", "bun", "run", lucideIconsSyncScriptPath, "--write")
}

// SyncLucideIconsCheck verifies the Lucide icon allowlist embedded by internal/profile.
func SyncLucideIconsCheck() error {
	return runCommandInDir(context.Background(), ".", "bun", "run", lucideIconsSyncScriptPath, "--check")
}

// SyncAgentLooks refreshes the list of agent looks embedded by internal/config.
func SyncAgentLooks() error {
	return runCommandInDir(context.Background(), ".", "bun", "run", agentLooksSyncScriptPath, "--write")
}

// SyncAgentLooksCheck verifies the list of agent looks embedded by internal/config.
func SyncAgentLooksCheck() error {
	return runCommandInDir(context.Background(), ".", "bun", "run", agentLooksSyncScriptPath, "--check")
}

// SyncEmojibase mirrors picker Emojibase JSON into web/public for native serving.
func SyncEmojibase() error {
	return runCommandInDir(context.Background(), ".", "bun", "run", emojibaseSyncScriptPath, "--write")
}

// SyncEmojibaseCheck verifies the mirrored Emojibase JSON in web/public.
func SyncEmojibaseCheck() error {
	return runCommandInDir(context.Background(), ".", "bun", "run", emojibaseSyncScriptPath, "--check")
}

// SyncMCPOAuthPageAssets mirrors the tokens, fonts and brand images the MCP OAuth callback page embeds.
func SyncMCPOAuthPageAssets() error {
	return runCommandInDir(context.Background(), ".", "bun", "run", oauthPageSyncScriptPath, "--write")
}

// SyncMCPOAuthPageAssetsCheck verifies the MCP OAuth callback page's embedded assets.
func SyncMCPOAuthPageAssetsCheck() error {
	return runCommandInDir(context.Background(), ".", "bun", "run", oauthPageSyncScriptPath, "--check")
}

// SyncMobileTheme regenerates the mobile app's Uniwind theme from the shared tokens.
func SyncMobileTheme() error {
	return runCommandInDir(context.Background(), ".", "bun", "run", mobileThemeScriptPath, "--write")
}

// SyncMobileThemeCheck verifies the mobile app's generated Uniwind theme.
func SyncMobileThemeCheck() error {
	return runCommandInDir(context.Background(), ".", "bun", "run", mobileThemeScriptPath, "--check")
}

// SyncMobileAgentHeads regenerates the agent heads of the mobile app from the agent looks library.
func SyncMobileAgentHeads() error {
	return runCommandInDir(context.Background(), ".", "bun", "run", mobileHeadsScriptPath, "--write")
}

// SyncMobileAgentHeadsCheck verifies the generated agent heads of the mobile app.
func SyncMobileAgentHeadsCheck() error {
	return runCommandInDir(context.Background(), ".", "bun", "run", mobileHeadsScriptPath, "--check")
}

// SyncDesignMD refreshes generated DESIGN.md token frontmatter and tables.
func SyncDesignMD() error {
	return runCommandInDir(context.Background(), ".", "bun", "run", designSyncScriptPath, "--write")
}

// SyncDesignMDCheck verifies generated DESIGN.md token frontmatter and tables.
func SyncDesignMDCheck() error {
	return runCommandInDir(
		context.Background(),
		".",
		"bun",
		"run",
		designSyncScriptPath,
		"--check",
		"--audit-site",
	)
}
