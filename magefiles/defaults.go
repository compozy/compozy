//go:build mage

package main

import "errors"

const (
	vxcVersion                = "v0.4.0"
	goLintTimeout             = "40m"
	goUnitTestTimeout         = "30m"
	goCheckptrTimeoutDefault  = "75m"
	goIntegrationPackageLimit = "2"
	goIntegrationTestTimeout  = "20m"
	goE2ETestTimeout          = "45m"
	gotestsumVersion          = "v1.13.0"
	binDir                    = "bin"
	cliBinary                 = "compozy"
	versionPackage            = "github.com/compozy/compozy/internal/version"
	webDistDir                = "web/dist"
	webDistIndex              = "web/dist/index.html"
	webDistDirEnvVar          = "COMPOZY_WEB_DIST_DIR"
	webAssetsModulePath       = "github.com/compozy/compozy-web-assets"
	webAssetsRemoteURL        = "https://github.com/compozy/compozy-web-assets.git"
	webAssetsModuleDistDir    = "dist"
	webAssetsMetadataFile     = "assets.go"
	webAssetsSourceRepository = "github.com/compozy/compozy"
	webAssetsTokenEnvVar      = "COMPOZY_WEB_ASSETS_TOKEN"
	releaseTokenEnvVar        = "RELEASE_TOKEN"
	daemonBinaryEnvVar        = "COMPOZY_TEST_DAEMON_BIN"
	stampedDaemonBinaryEnvVar = "COMPOZY_TEST_STAMPED_DAEMON_BIN"
	catalogBinaryEnvVar       = "COMPOZY_TEST_CATALOG_BIN"
	driverBinaryEnvVar        = "COMPOZY_TEST_ACPMOCK_DRIVER_BIN"
	dbSeederBinaryEnvVar      = "COMPOZY_TEST_DATABASE_SEEDER_BIN"
	designSyncScriptPath      = "scripts/sync-design-md.mjs"
	fontSizeSyncScriptPath    = "scripts/sync-font-size-classes.mjs"
	lucideIconsSyncScriptPath = "scripts/sync-lucide-icons.mjs"
	agentLooksSyncScriptPath  = "scripts/sync-agent-looks.mjs"
	emojibaseSyncScriptPath   = "scripts/sync-emojibase.mjs"
	oauthPageSyncScriptPath   = "scripts/sync-mcp-oauth-page-assets.mjs"
	mobileThemeScriptPath     = "mobile/scripts/generate-theme.ts"
	mobileHeadsScriptPath     = "mobile/scripts/generate-agent-heads.ts"
)

type mageStep struct {
	name string
	run  func() error
}

var Default = Verify

var (
	errLaneBinaryOverrideDirectory     = errors.New("lane binary override points to directory")
	errLaneBinaryOverrideNotExecutable = errors.New("lane binary override is not executable")
)

type webAssetsGitCredentials struct {
	dir string
	env map[string]string
}

type webAssetsMetadata struct {
	BuildDigest      string
	SourceRepository string
	SourceCommit     string
}

type webAssetsSemver struct {
	major int
	minor int
	patch int
}
