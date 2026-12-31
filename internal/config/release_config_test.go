package config

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"text/template"
	"time"

	"gopkg.in/yaml.v3"
)

func TestGoReleaserConfigPreservesTrustArtifactsAndPackageTargets(t *testing.T) {
	t.Parallel()

	root := findRepoRootForReleaseConfigTest(t)
	data, err := os.ReadFile(filepath.Join(root, ".goreleaser.yml"))
	if err != nil {
		t.Fatalf("os.ReadFile(.goreleaser.yml) error = %v", err)
	}

	var cfg map[string]any
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("yaml.Unmarshal(.goreleaser.yml) error = %v", err)
	}

	t.Run(
		"Should sign the standalone macOS CLI only during release and verify both architectures before publication",
		func(t *testing.T) {
			t.Parallel()
			signing := firstMapAt(t, mapAt(t, cfg, "notarize"), "macos")
			assertContainsText(
				t,
				"CLI signature switch",
				stringAt(t, signing, "enabled"),
				"isEnvSet \"MACOS_SIGN_P12\"",
			)
			if !stringSliceContains(sliceAt(t, signing, "ids"), "compozy") {
				t.Fatal("missing CLI build in macOS signing")
			}
			credentials := mapAt(t, signing, "sign")
			assertContainsText(t, "CLI certificate", stringAt(t, credentials, "certificate"), ".Env.MACOS_SIGN_P12")
			assertContainsText(t, "CLI password", stringAt(t, credentials, "password"), ".Env.MACOS_SIGN_PASSWORD")
			workflow := readTextFile(t, root, filepath.Join(".github", "workflows", "release.yml"))
			dryRun := workflowJobSection(t, workflow, "dry-run", "desktop-dry-run")
			assertNotContainsText(t, "dry run signing credentials", dryRun, "MACOS_SIGN_P12")
			release := workflowJobSection(t, workflow, "release", "desktop-compatibility")
			assertContainsText(t, "CLI certificate", release, "MACOS_SIGN_P12: ${{ secrets.APPLE_CERTIFICATE }}")
			final := workflowJobSection(t, workflow, "desktop-finalize", "cli-public-install-smoke")
			assertContainsText(t, "both Darwin architectures", final, "for arch in arm64 x86_64")
			assertContainsText(t, "Developer ID", final, "codesign --verify --strict")
			assertContainsText(t, "daemon signing policy", final, "internal/macsec/daemon.requirement")
			if strings.Index(final, "codesign --verify") >= strings.Index(final, "-F draft=false") {
				t.Fatal("signature verification must precede publication")
			}
		},
	)

	t.Run("Should preserve checksum signing configuration", func(t *testing.T) {
		checksum := mapAt(t, cfg, "checksum")
		if got, want := stringAt(t, checksum, "name_template"), "checksums.txt"; got != want {
			t.Fatalf("checksum.name_template = %q, want %q", got, want)
		}
		if got, want := stringAt(t, checksum, "algorithm"), "sha256"; got != want {
			t.Fatalf("checksum.algorithm = %q, want %q", got, want)
		}

		signs := sliceAt(t, cfg, "signs")
		if len(signs) == 0 {
			t.Fatal("signs is empty, want checksum signing preserved")
		}
		firstSign := asMap(t, signs[0], "signs[0]")
		if got, want := stringAt(t, firstSign, "cmd"), "cosign"; got != want {
			t.Fatalf("signs[0].cmd = %q, want %q", got, want)
		}
		if got, want := stringAt(t, firstSign, "artifacts"), "checksum"; got != want {
			t.Fatalf("signs[0].artifacts = %q, want %q", got, want)
		}
		if !stringSliceContains(sliceAt(t, firstSign, "args"), "sign-blob") {
			t.Fatalf("signs[0].args = %#v, want sign-blob", firstSign["args"])
		}
		if got, want := stringAt(t, firstSign, "signature"), "${artifact}.sigstore.json"; got != want {
			t.Fatalf("signs[0].signature = %q, want %q", got, want)
		}
		if !stringSliceContains(sliceAt(t, firstSign, "args"), "--bundle=${signature}") {
			t.Fatalf("signs[0].args = %#v, want --bundle=${signature}", firstSign["args"])
		}
		assertEqualString(t, "signs[0].if", stringAt(t, firstSign, "if"), "{{ not .IsSnapshot }}")
	})

	t.Run("Should preserve SBOM artifact coverage", func(t *testing.T) {
		t.Parallel()

		sboms := sliceAt(t, cfg, "sboms")
		assertUniqueSBOMIDs(t, sboms)
		assertSBOMArtifact(t, sboms, "archive", "archive")
		assertSBOMArtifact(t, sboms, "package", "package")
		assertSBOMArtifact(t, sboms, "source", "source")
	})

	t.Run("Should build embedded web bundle before release binaries", func(t *testing.T) {
		t.Parallel()

		before := mapAt(t, cfg, "before")
		hooks := sliceAt(t, before, "hooks")
		if !stringSliceContains(hooks, "go run github.com/magefile/mage@v1.17.2 webBuild") {
			t.Fatalf("before.hooks = %#v, want webBuild before GoReleaser builds embedded web assets", hooks)
		}
		if !stringSliceContains(hooks, "go run github.com/magefile/mage@v1.17.2 webAssetsCheck") {
			t.Fatalf("before.hooks = %#v, want webAssetsCheck before GoReleaser builds binaries", hooks)
		}
		for _, hook := range []string{"go run github.com/magefile/mage@v1.17.2 thirdPartyNotices", "bash scripts/render-shell-completions.sh"} {
			if !stringSliceContains(hooks, hook) {
				t.Fatalf("missing package hook %q", hook)
			}
		}
		if !stringSliceContains(hooks, "bash scripts/render-install-script.sh {{ .Tag }} .artifacts/install.sh") {
			t.Fatalf("before.hooks = %#v, want the installer rendered with the release tag", hooks)
		}
	})

	t.Run("Should validate update archives with the runtime policy before publishing", func(t *testing.T) {
		t.Parallel()

		hooks := sliceAt(t, cfg, "before_publish")
		if len(hooks) != 1 {
			t.Fatalf("before_publish len = %d, want 1 update archive policy hook", len(hooks))
		}
		hook := asMap(t, hooks[0], "before_publish[0]")
		if !stringSliceContains(sliceAt(t, hook, "ids"), "compozy-archive") {
			t.Fatalf("before_publish[0].ids = %#v, want compozy-archive", hook["ids"])
		}
		gotArtifacts := stringsFromSlice(t, sliceAt(t, hook, "artifacts"), "before_publish[0].artifacts")
		if wantArtifacts := []string{"archive"}; !slices.Equal(gotArtifacts, wantArtifacts) {
			t.Fatalf("before_publish[0].artifacts = %#v, want %#v", gotArtifacts, wantArtifacts)
		}
		command := stringAt(t, hook, "cmd")
		for _, want := range []string{"updateArchiveCheck", "{{ .ArtifactPath }}"} {
			if !strings.Contains(command, want) {
				t.Fatalf("before_publish[0].cmd = %q, want %q", command, want)
			}
		}
		output, ok := hook["output"].(bool)
		if !ok || !output {
			t.Fatalf("before_publish[0].output = %#v, want true", hook["output"])
		}
	})

	t.Run("Should publish stable archives and curl installer asset", func(t *testing.T) {
		t.Parallel()

		archives := sliceAt(t, cfg, "archives")
		if len(archives) != 1 {
			t.Fatalf("archives len = %d, want 1", len(archives))
		}
		archive := asMap(t, archives[0], "archives[0]")
		if got, want := stringAt(t, archive, "id"), "compozy-archive"; got != want {
			t.Fatalf("archives[0].id = %q, want %q", got, want)
		}
		nameTemplate := stringAt(t, archive, "name_template")
		for _, want := range []string{
			"{{ .ProjectName }}_{{ .Os }}_",
			`{{- if eq .Arch "amd64" }}x86_64`,
			`{{- else }}{{ .Arch }}{{ end }}`,
		} {
			if !strings.Contains(nameTemplate, want) {
				t.Fatalf("archives[0].name_template = %q, want to contain %q", nameTemplate, want)
			}
		}
		if strings.Contains(nameTemplate, "{{ .Version }}") {
			t.Fatalf("archives[0].name_template = %q, want stable name without version", nameTemplate)
		}

		release := mapAt(t, cfg, "release")
		github := mapAt(t, release, "github")
		if got, want := stringAt(t, github, "owner"), "compozy"; got != want {
			t.Fatalf("release.github.owner = %q, want %q", got, want)
		}
		if got, want := stringAt(t, github, "name"), "compozy"; got != want {
			t.Fatalf("release.github.name = %q, want %q", got, want)
		}

		extraFiles := sliceAt(t, release, "extra_files")
		assertReleaseExtraFile(t, extraFiles, "./.artifacts/install.sh", "install.sh")
	})

	t.Run("Should keep Homebrew publishing outside deprecated GoReleaser targets", func(t *testing.T) {
		t.Parallel()

		if _, ok := cfg["homebrew_casks"]; ok {
			t.Fatal("homebrew_casks configured, want the existing Formula/compozy.rb channel")
		}
		if _, ok := cfg["brews"]; ok {
			t.Fatal("brews configured, want no deprecated GoReleaser Homebrew publisher")
		}
	})

	t.Run("Should configure Linux package targets", func(t *testing.T) {
		t.Parallel()

		nfpms := sliceAt(t, cfg, "nfpms")
		if len(nfpms) != 1 {
			t.Fatalf("nfpms len = %d, want 1", len(nfpms))
		}
		nfpm := asMap(t, nfpms[0], "nfpms[0]")
		if got, want := stringAt(t, nfpm, "id"), "compozy-linux-packages"; got != want {
			t.Fatalf("nfpms[0].id = %q, want %q", got, want)
		}
		if !stringSliceContains(sliceAt(t, nfpm, "ids"), "compozy") {
			t.Fatalf("nfpms[0].ids = %#v, want compozy build id", nfpm["ids"])
		}
		files := map[string]string{}
		for _, entry := range sliceAt(t, nfpm, "contents") {
			file := asMap(t, entry, "nfpm contents")
			files[stringAt(t, file, "dst")] = stringAt(t, file, "src")
		}
		for dst, source := range map[string]string{
			"/usr/share/doc/compozy/copyright":                  "LICENSE",
			"/usr/share/doc/compozy/THIRD_PARTY_NOTICES.md":     ".artifacts/THIRD_PARTY_NOTICES.md",
			"/usr/share/bash-completion/completions/compozy":    ".artifacts/completions/compozy.bash",
			"/usr/share/zsh/site-functions/_compozy":            ".artifacts/completions/compozy.zsh",
			"/usr/share/fish/vendor_completions.d/compozy.fish": ".artifacts/completions/compozy.fish",
		} {
			assertEqualString(t, "package file "+dst, files[dst], source)
		}
		formats := sliceAt(t, nfpm, "formats")
		for _, want := range []string{"deb", "rpm", "archlinux"} {
			if !stringSliceContains(formats, want) {
				t.Fatalf("nfpms[0].formats = %#v, want %s", formats, want)
			}
		}
	})

	t.Run("Should configure public NPM package target", func(t *testing.T) {
		t.Parallel()

		npms := sliceAt(t, cfg, "npms")
		if len(npms) != 1 {
			t.Fatalf("npms len = %d, want 1", len(npms))
		}
		npm := asMap(t, npms[0], "npms[0]")
		assertEqualString(t, "npms[0].name", stringAt(t, npm, "name"), "@compozy/cli")
		if !stringSliceContains(sliceAt(t, npm, "ids"), "compozy-archive") {
			t.Fatalf("npms[0].ids = %#v, want compozy-archive", npm["ids"])
		}
		assertEqualString(t, "npms[0].access", stringAt(t, npm, "access"), "public")
		format := stringAt(t, npm, "format")
		assertEqualString(t, "npms[0].format", format, "tar.gz")
		archive := firstMapAt(t, cfg, "archives")
		for _, platform := range stringsFromSlice(t, sliceAt(t, firstMapAt(t, cfg, "builds"), "goos"), "goos") {
			formats := sliceAt(t, archive, "formats")
			for _, value := range sliceAt(t, archive, "format_overrides") {
				override := asMap(t, value, "archive override")
				if stringAt(t, override, "goos") == platform {
					formats = sliceAt(t, override, "formats")
				}
			}
			if !stringSliceContains(formats, format) ||
				(platform == "windows" && !stringSliceContains(formats, "zip")) {
				t.Fatalf(
					"%s archive formats %v must support npm %q and retain the Windows zip",
					platform,
					formats,
					format,
				)
			}
		}
		assertEqualString(
			t,
			"npms[0].repository",
			stringAt(t, npm, "repository"),
			"git+https://github.com/compozy/compozy.git",
		)
		assertEqualString(t, "npms[0].homepage", stringAt(t, npm, "homepage"), "https://compozy.com")
		assertEqualString(t, "npms[0].tag", stringAt(t, npm, "tag"), "{{ .Env.NPM_TAG }}")
		disableTemplate := stringAt(t, npm, "disable")
		assertEqualString(
			t,
			"npms[0].disable",
			disableTemplate,
			`{{ eq (index .Env "GORELEASER_PUBLISH_NPM") "false" }}`,
		)

		cases := []struct {
			name string
			env  map[string]string
			want string
		}{
			{
				name: "Should keep package generation enabled when the publish control is absent",
				env:  map[string]string{},
				want: "false",
			},
			{
				name: "Should disable the NPM publisher when publication is deferred",
				env:  map[string]string{"GORELEASER_PUBLISH_NPM": "false"},
				want: "true",
			},
			{
				name: "Should keep the NPM publisher enabled when publication is allowed",
				env:  map[string]string{"GORELEASER_PUBLISH_NPM": "true"},
				want: "false",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				tmpl, err := template.New("npm-disable").Option("missingkey=error").Parse(disableTemplate)
				if err != nil {
					t.Fatalf("template.Parse(npms[0].disable) error = %v", err)
				}

				var rendered strings.Builder
				if err := tmpl.Execute(&rendered, map[string]any{"Env": tc.env}); err != nil {
					t.Fatalf("template.Execute(npms[0].disable) error = %v", err)
				}
				if got := rendered.String(); got != tc.want {
					t.Fatalf("rendered npms[0].disable = %q, want %q", got, tc.want)
				}
			})
		}
	})

	t.Run("Should use supported publication policy without an AUR target", func(t *testing.T) {
		t.Parallel()

		release := mapAt(t, cfg, "release")
		assertEqualString(
			t,
			"release.prerelease",
			stringAt(t, release, "prerelease"),
			"auto",
		)
		assertEqualString(
			t,
			"release.make_latest",
			stringAt(t, release, "make_latest"),
			"{{ .Env.GITHUB_MAKE_LATEST }}",
		)
		assertEqualString(
			t,
			"release.name_template",
			stringAt(t, release, "name_template"),
			"CompozyOS {{ .Version }} — {{ .Env.RELEASE_CHANNEL }}",
		)
		for _, key := range []string{"aurs", "aursources"} {
			if _, ok := cfg[key]; ok {
				t.Fatalf("%s configured, want no active AUR publisher", key)
			}
		}
	})
}

func TestHomebrewFormulaRendererPreservesLegacyFormulaIdentity(t *testing.T) {
	t.Parallel()

	root := findRepoRootForReleaseConfigTest(t)
	checksumsPath := filepath.Join(t.TempDir(), "checksums.txt")
	checksums := strings.Join([]string{
		strings.Repeat("1", 64) + "  compozy_darwin_x86_64.tar.gz",
		strings.Repeat("2", 64) + "  compozy_darwin_arm64.tar.gz",
		strings.Repeat("3", 64) + "  compozy_linux_x86_64.tar.gz",
		strings.Repeat("4", 64) + "  compozy_linux_arm64.tar.gz",
	}, "\n") + "\n"
	if err := os.WriteFile(checksumsPath, []byte(checksums), 0o600); err != nil {
		t.Fatalf("os.WriteFile(checksums) error = %v", err)
	}
	formulaPath := filepath.Join(t.TempDir(), "Formula", "compozy.rb")
	cmd := exec.CommandContext(
		t.Context(),
		"bash",
		filepath.Join(root, "scripts", "render-homebrew-formula.sh"),
		"--release-repo", "compozy/compozy",
		"--release-version", "9.9.9",
		"--release-tag", "v9.9.9",
		"--checksums", checksumsPath,
		"--output", formulaPath,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("render-homebrew-formula.sh error = %v, output = %s", err, output)
	}
	formula := readTextFile(t, "", formulaPath)
	for _, snippet := range []string{
		"class Compozy < Formula",
		`version "9.9.9"`,
		`license "MIT"`,
		"https://github.com/compozy/compozy/releases/download/v9.9.9/compozy_darwin_arm64.tar.gz",
		"https://github.com/compozy/compozy/releases/download/v9.9.9/compozy_linux_x86_64.tar.gz",
		`bin.install "compozy"`,
		`system "#{bin}/compozy", "version"`,
	} {
		assertContainsText(t, "Homebrew formula", formula, snippet)
	}
}

func TestGoReleaserArchivesStayAlignedWithPublicInstaller(t *testing.T) {
	t.Parallel()

	root := findRepoRootForReleaseConfigTest(t)
	goreleaser := readYAMLMap(t, root, ".goreleaser.yml")
	installScript := readTextFile(t, root, filepath.Join("scripts", "install.template.sh"))

	projectName := stringAt(t, goreleaser, "project_name")
	assertEqualString(t, "goreleaser project_name", projectName, "compozy")
	build := firstMapAt(t, goreleaser, "builds")
	buildID := stringAt(t, build, "id")
	assertEqualString(t, "build id", buildID, "compozy")
	assertEqualString(t, "build binary", stringAt(t, build, "binary"), "compozy")
	assertEqualString(t, "build main", stringAt(t, build, "main"), ".")
	ldflags := strings.Join(stringsFromSlice(t, sliceAt(t, build, "ldflags"), "builds[0].ldflags"), "\n")
	assertContainsText(
		t,
		"GoReleaser ldflags",
		ldflags,
		"github.com/compozy/compozy/internal/version.Version",
	)
	assertContainsText(t, "reproducible build date", ldflags, "BuildDate={{ .CommitDate }}")
	assertNotContainsText(t, "nondeterministic build date", ldflags, "BuildDate={{ .Date }}")
	assertNotContainsText(t, "GoReleaser ldflags", ldflags, "github.com/pedronauck/compozy")

	archive := firstMapAt(t, goreleaser, "archives")
	if !stringSliceContains(sliceAt(t, archive, "ids"), buildID) {
		t.Fatalf("archives[0].ids = %#v, want build id %q", archive["ids"], buildID)
	}
	nameTemplate := stringAt(t, archive, "name_template")
	for _, fragment := range []string{
		"{{ .ProjectName }}_{{ .Os }}_",
		`{{- if eq .Arch "amd64" }}x86_64`,
		`{{- else if eq .Arch "386" }}i386`,
		`{{- else }}{{ .Arch }}{{ end }}`,
	} {
		if !strings.Contains(nameTemplate, fragment) {
			t.Fatalf("archives[0].name_template = %q, want fragment %q", nameTemplate, fragment)
		}
	}
	if !strings.Contains(installScript, `ARCHIVE_NAME="compozy_${OS}_${ARCH}.tar.gz"`) {
		t.Fatalf("install.sh archive naming must stay aligned with GoReleaser template")
	}
	buildsInfo := mapAt(t, archive, "builds_info")
	assertEqualString(t, "archive binary owner", stringAt(t, buildsInfo, "owner"), "root")
	assertEqualString(t, "archive binary group", stringAt(t, buildsInfo, "group"), "root")
	assertEqualInt(t, "archive binary mode", intAt(t, buildsInfo, "mode"), 0o755)
	assertEqualString(t, "archive binary mtime", stringAt(t, buildsInfo, "mtime"), "{{ .CommitDate }}")

	archiveFiles := sliceAt(t, archive, "files")
	if len(archiveFiles) != 4 {
		t.Fatalf("archives[0].files length = %d, want 4", len(archiveFiles))
	}
	for index, wantSource := range []string{"CHANGELOG.md", "LICENSE", "README.md", ".artifacts/THIRD_PARTY_NOTICES.md"} {
		file := asMap(t, archiveFiles[index], fmt.Sprintf("archives[0].files[%d]", index))
		assertEqualString(t, "archive file source", stringAt(t, file, "src"), wantSource)
		info := mapAt(t, file, "info")
		assertEqualString(t, "archive file owner", stringAt(t, info, "owner"), "root")
		assertEqualString(t, "archive file group", stringAt(t, info, "group"), "root")
		assertEqualInt(t, "archive file mode", intAt(t, info, "mode"), 0o644)
		assertEqualString(t, "archive file mtime", stringAt(t, info, "mtime"), "{{ .CommitDate }}")
	}

	goos := stringsFromSlice(t, sliceAt(t, build, "goos"), "builds[0].goos")
	goarch := stringsFromSlice(t, sliceAt(t, build, "goarch"), "builds[0].goarch")
	for _, platform := range []string{"linux", "darwin"} {
		if !stringListContains(goos, platform) {
			t.Fatalf("builds[0].goos = %#v, want installer platform %q", goos, platform)
		}
	}
	for _, arch := range []string{"amd64", "arm64"} {
		if !stringListContains(goarch, arch) {
			t.Fatalf("builds[0].goarch = %#v, want installer architecture %q", goarch, arch)
		}
	}

	release := mapAt(t, goreleaser, "release")
	github := mapAt(t, release, "github")
	releaseRepo := shellAssignment(t, installScript, "RELEASE_REPO")
	goreleaserRepo := stringAt(t, github, "owner") + "/" + stringAt(t, github, "name")
	assertEqualString(t, "installer RELEASE_REPO", releaseRepo, goreleaserRepo)
	if !strings.Contains(installScript, `TARGET="${INSTALL_DIR}/compozy"`) {
		t.Fatalf("install.sh must install the same binary name GoReleaser builds")
	}
	t.Run("Should default to the rendered placeholder pin with COMPOZY_VERSION override", func(t *testing.T) {
		t.Parallel()

		installerVersion := shellAssignment(t, installScript, "VERSION")
		if got, want := installerVersion, "${COMPOZY_VERSION:-__COMPOZY_PINNED_VERSION__}"; got != want {
			t.Fatalf("installer template VERSION = %q, want %q", got, want)
		}
	})
	assertNotContainsText(t, "installer", installScript, "resolve_latest_release_tag")
	assertNotContainsText(t, "installer", installScript, "releases/latest")
}

func TestReleaseTemplatesStayAlignedWithPublicInstallMethods(t *testing.T) {
	t.Parallel()

	root := findRepoRootForReleaseConfigTest(t)
	header := readTextFile(t, root, ".goreleaser.release-header.md.tmpl")
	footer := readTextFile(t, root, ".goreleaser.release-footer.md.tmpl")

	t.Run("Should keep release header aligned with public install methods", func(t *testing.T) {
		t.Parallel()

		for _, snippet := range []string{
			"npm install -g @compozy/cli@beta",
			"curl -fsSL https://compozy.com/install.sh | sh",
			"Verified Binary Installer",
			"#### Binary Download",
		} {
			assertContainsText(t, "GoReleaser release header", header, snippet)
		}
		assertContainsText(
			t,
			"GoReleaser release header",
			header,
			"{{- if eq .Env.HOMEBREW_SKIP_UPLOAD \"true\" }}\nHomebrew is intentionally unavailable for this prerelease.\n{{- else }}\n\n#### Homebrew\n```bash\nbrew install compozy/compozy/compozy\n```",
		)
		assertNotContainsText(t, "GoReleaser release header", header, "github.com/pedronauck/compozy")
		assertNotContainsText(t, "GoReleaser release header", header, "go install")
	})

	t.Run("Should keep release footer honest about verification posture", func(t *testing.T) {
		t.Parallel()

		for _, snippet := range []string{
			"### Verification posture",
			"`make test-e2e-nightly-only`",
			"`goreleaser release --clean --prepare`",
			"`goreleaser publish`",
			"`checksums.txt.sigstore.json`",
			"Syft SBOMs for archives, packages, and source",
			"does not claim a manual post-release install smoke",
		} {
			assertContainsText(t, "GoReleaser release footer", footer, snippet)
		}
		assertNotContainsText(t, "GoReleaser release footer", footer, "All release artifacts are signed")
		assertNotContainsText(t, "GoReleaser release footer", footer, "production-ready")
	})
}

// The workflow on the default branch must bind a label request to one live PR.
// Execute its shell step with GitHub metadata only, including the empty PR list on fork runs.
func TestFullCIRequests(t *testing.T) {
	t.Parallel()

	root := findRepoRootForReleaseConfigTest(t)
	signal := readYAMLMap(t, root, ".github/workflows/ci-full.yml")
	worker := readYAMLMap(t, root, ".github/workflows/ci-full-rerun.yml")
	trigger := mapAt(t, mapAt(t, signal, "on"), "pull_request")
	if !slices.Equal(stringsFromSlice(t, sliceAt(t, trigger, "types"), "request events"), []string{"labeled"}) ||
		len(mapAt(t, signal, "permissions")) != 0 {
		t.Fatal("only an unprivileged label event can request a repeat")
	}
	const guard = "github.event.label.name == 'ci:full'"
	const prefix = "Full CI for PR "
	assertEqualString(t, "request guard", stringAt(t, mapAt(t, mapAt(t, signal, "jobs"), "request"), "if"), guard)
	assertEqualString(t, "request title", stringAt(t, signal, "run-name"),
		"${{ "+guard+" && format('"+prefix+"{0}', github.event.number) || 'Ignore label' }}")
	listener := mapAt(t, mapAt(t, worker, "on"), "workflow_run")
	if !slices.Equal(stringsFromSlice(t, sliceAt(t, listener, "workflows"), "source workflows"),
		[]string{stringAt(t, signal, "name")}) {
		t.Fatal("the repeat must observe the label workflow only")
	}
	job := mapAt(t, mapAt(t, worker, "jobs"), "request")
	group := stringAt(t, mapAt(t, job, "concurrency"), "group")
	assertContainsText(t, "label isolation", group, "github.event.workflow_run.display_title || github.run_id")
	if len(sliceAt(t, job, "steps")) != 1 {
		t.Fatal("the repeat must use one metadata step without checkout or artifact download")
	}
	run := stringAt(t, firstMapAt(t, job, "steps"), "run")
	assertNotContainsText(t, "shell interpolation", run, "${{")
	const gh = `
gh() {
  case "$*" in
    "api repos/org/project/actions/runs/11")
      jq -n '{event:"pull_request", path:".github/workflows/ci-full.yml", conclusion:"success", display_title:env.TITLE}
        | if env.CASE == "other workflow" then .path = ".github/workflows/other.yml" else . end' ;;
    "api repos/org/project/pulls/7")
      jq -n --arg phase "$(cat calls)" '
        {state:"open", head:{repo:{id:42}, ref:"feature", sha:"abc"}, labels:[{name:"ci:full"}]}
        | if env.CASE == "wrong project" then .head.repo.id = 41
          elif env.CASE == "wrong branch" then .head.ref = "other"
          elif env.CASE == "closed PR" then .state = "closed"
          elif env.CASE == "head changed" and $phase == "watch" then .head.sha = "def"
          elif env.CASE == "label removed" and $phase == "watch" then .labels = []
          else . end' ;;
    "api repos/org/project/actions/workflows/ci.yml/runs?event=pull_request&head_sha=abc")
      jq -n 'def candidate: {id:12, event:"pull_request", head_repository:{id:42}, head_branch:"feature",
        head_sha:"abc", pull_requests:(if env.CASE == "fork" then [] else [{number:7}] end)};
        {workflow_runs:[
          (candidate | .id=13 | .head_repository.id=43),
          (candidate | .id=14 | .head_branch="other"),
          (candidate | .id=15 | .pull_requests=[{number:8}]),
          (candidate | .id=16 | .event="push"),
          (candidate | .id=17 | .head_sha="def"),
          (if env.CASE == "no matching run" then empty else (candidate | .id=10), candidate end)
        ]}' ;;
    "run watch 12 --interval 60") echo watch >> calls ;;
    "run rerun 12") echo rerun >> calls ;;
    *) echo "Unexpected GitHub call: $*" >&2; return 1 ;;
  esac
}
`
	for _, tc := range []struct{ name, title, calls string }{
		{"same repository", prefix + "7", "watch\nrerun\n"},
		{"fork", prefix + "7", "watch\nrerun\n"},
		{"other label while ci:full is present", "Ignore label", ""},
		{"invalid PR number", prefix + "7/other", ""},
		{"other workflow", prefix + "7", ""},
		{"wrong project", prefix + "7", ""},
		{"wrong branch", prefix + "7", ""},
		{"closed PR", prefix + "7", ""},
		{"head changed", prefix + "7", "watch\n"},
		{"label removed", prefix + "7", "watch\n"},
		{"no matching run", prefix + "7", ""},
	} {
		t.Run("Should select the current CI run for "+tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "calls"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), "bash", "-c", gh+run)
			cmd.Dir = dir
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GH_REPO=org/project", "REQUEST_ID=11",
				"HEAD_SHA=abc", "HEAD_REPO_ID=42", "HEAD_REF=feature", "TITLE=" + tc.title, "CASE=" + tc.name}
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("request failed: %v\n%s", err, output)
			}
			assertEqualString(t, "CI actions", readTextFile(t, dir, "calls"), tc.calls)
		})
	}
}

func TestReleaseWorkflowConsumesExplicitPlan(t *testing.T) {
	t.Parallel()

	root := findRepoRootForReleaseConfigTest(t)
	workflow := readTextFile(t, root, filepath.Join(".github", "workflows", "release.yml"))

	for _, snippet := range []string{
		"release_ref:",
		"release_version:",
		"release_channel:",
		"release_previous_tag:",
		"release_git_range:",
		"release_initial:",
		"github.com/compozy/releasepr@v0.0.35",
		"Dispatch this workflow from main. Use release_ref for the source branch.",
		"name: Synchronize explicit release web assets",
		`go run "${mage_module}" webAssetsCheck`,
		`go run "${mage_module}" releaseWebAssetsSync`,
		`target_branch="${RELEASE_REF_INPUT#refs/heads/}"`,
		`git show-ref --verify --quiet "${target_remote_ref}"`,
		`git add go.mod go.sum`,
		`git push origin "HEAD:refs/heads/${target_branch}"`,
		`echo "ref=$(git rev-parse HEAD)"`,
		"go run \"${PR_RELEASE_MODULE}\" plan",
		"if [[ \"${GITHUB_EVENT_NAME}\" == \"workflow_dispatch\" ]]",
		"allow_existing_tag_args+=(--allow-existing-tag)",
		"\"${allow_existing_tag_args[@]}\"",
		"render-and-validate-release-body.sh",
		`scripts/resolve-auto-release-identity.sh "${RELEASE_AUTO_CHANNEL}"`,
		"vars.RELEASE_AUTO_CHANNEL == 'stable' || vars.RELEASE_AUTO_CHANNEL == 'beta'",
		"validate-release-body.sh",
		"PR_RELEASE_LOG_LEVEL: error",
		"scripts/release-plan-contract.sh",
		"ref: ${{ needs.release-plan.outputs.release_ref }}",
		"if [[ \"$(git rev-parse HEAD)\" != \"${RELEASE_COMMIT}\" ]]",
		"ensure_annotated_tag \"${RELEASE_TAG}\"",
		"sdk_go_tag=\"sdk/go/${RELEASE_TAG}\"",
		"git push --atomic origin \"refs/tags/${RELEASE_TAG}\" \"refs/tags/${sdk_go_tag}\"",
		"scripts/publish-sdk-package.sh sdk/typescript \"${RELEASE_VERSION}\" \"${NPM_TAG}\"",
		"scripts/publish-sdk-package.sh sdk/client \"${RELEASE_VERSION}\" \"${NPM_TAG}\"",
		"scripts/publish-sdk-package.sh --dry-run sdk/react 0.0.0-beta.0 beta",
		`scripts/publish-sdk-package.sh sdk/react "${RELEASE_VERSION}" "${NPM_TAG}"`,
		"react_sdk_state: ${{ steps.publication.outputs.react_sdk_state }}",
		"if: needs.release.outputs.react_sdk_state == 'missing'",
		"scripts/publish-sdk-package.sh --dry-run sdk/client 0.0.0-beta.0 beta",
		"client_sdk_state: ${{ steps.publication.outputs.client_sdk_state }}",
		"if: needs.release.outputs.client_sdk_state == 'missing'",
		"scripts/release-npm-readiness.sh",
		"GORELEASER_CURRENT_TAG: ${{ needs.release-plan.outputs.release_tag }}",
		"RELEASE_VERSION: ${{ needs.release-plan.outputs.release_version }}",
		"RELEASE_CHANNEL: ${{ needs.release-plan.outputs.release_channel }}",
		"COMPOZY_RELEASE_CHANNEL: ${{ needs.release-plan.outputs.desktop_channel }}",
		`--channel "${{ needs.release-plan.outputs.desktop_channel }}"`,
		"desktop_channel: ${{ steps.desktop-feed.outputs.desktop_channel }}",
		`release) desktop_channel="${RELEASE_CHANNEL}" ;;`,
		`stable) desktop_channel="stable" ;;`,
		"go run ./cmd/compozy-desktop-release compatibility-channels --channel",
		"ARTIFACT_NAME: desktop-release-${{ matrix.id }}-${{ needs.release-plan.outputs.desktop_channel }}",
		"name: desktop-release-${{ matrix.id }}-${{ needs.release-plan.outputs.desktop_channel }}",
		"GITHUB_PRERELEASE: ${{ needs.release-plan.outputs.github_prerelease }}",
		"GITHUB_MAKE_LATEST: ${{ needs.release-plan.outputs.github_make_latest }}",
		"NPM_TAG: ${{ needs.release-plan.outputs.npm_tag }}",
		"HOMEBREW_SKIP_UPLOAD: ${{ needs.release-plan.outputs.homebrew_skip_upload }}",
		"if: needs.release-plan.outputs.homebrew_skip_upload == 'false'",
		"scripts/render-homebrew-formula.sh",
		"repository: compozy/homebrew-compozy",
		"--output .release-homebrew/Formula/compozy.rb",
	} {
		assertContainsText(t, "release workflow", workflow, snippet)
	}
	for _, forbidden := range []string{
		"git cliff --bumped-version",
		"GITHUB_HEAD_REF",
		"RELEASE_PR_TITLE",
		"@compozy/compozy",
		"compozy/compozy",
		"schedule:",
		"aurs:",
		"aursources:",
		"secrets.COMPOZY_WEB_ASSETS_TOKEN || secrets.RELEASE_TOKEN",
		"cp RELEASE_BODY.md",
		"Publish site changelog receipt",
		"release:site-changelog",
		"sed -i -E",
		`git describe --tags --abbrev=0 "${RELEASE_TAG}^"`,
	} {
		assertNotContainsText(t, "release workflow", workflow, forbidden)
	}
	if got := strings.Count(workflow, `go run "${PR_RELEASE_MODULE}" plan`); got != 2 {
		t.Fatalf("release workflow plan invocation count = %d, want dry-run and production plans", got)
	}
	if got := strings.Count(workflow, "--allow-existing-tag"); got != 1 {
		t.Fatalf("release recovery flag count = %d, want production manual recovery only", got)
	}
	if got := strings.Count(workflow, "\n            validate-release-body.sh\n"); got != 1 {
		t.Fatalf("release body validator staging count = %d, want 1", got)
	}
	if got := strings.Count(workflow, `render-and-validate-release-body.sh`); got != 3 {
		t.Fatalf("release body render/validation reference count = %d, want staging plus two invocations", got)
	}
	if got := strings.Count(workflow, `name: Synchronize explicit release web assets`); got != 1 {
		t.Fatalf("explicit web assets synchronization count = %d, want 1", got)
	}

	t.Run("Should expose dedicated and fallback web assets publication authority", func(t *testing.T) {
		t.Parallel()

		releasePlan := workflowJobSection(t, workflow, "release-plan", "release-preflight")
		start := strings.Index(releasePlan, "      - name: Synchronize explicit release web assets\n")
		end := strings.Index(releasePlan, "      - name: Resolve release identity\n")
		if start < 0 || end <= start {
			t.Fatalf("explicit web assets synchronization section bounds = %d/%d, want ordered markers", start, end)
		}
		syncStep := releasePlan[start:end]
		assertContainsText(t, "dedicated web assets token", syncStep,
			"COMPOZY_WEB_ASSETS_TOKEN: ${{ secrets.COMPOZY_WEB_ASSETS_TOKEN }}")
		assertContainsText(t, "fallback release token", syncStep,
			"RELEASE_TOKEN: ${{ secrets.RELEASE_TOKEN }}")
	})

	t.Run("Should build fresh assets before checking their pin and stop on build failure", func(t *testing.T) {
		t.Parallel()

		cfg := parseYAMLMap(t, []byte(workflow), "release workflow")
		steps := sliceAt(t, mapAt(t, mapAt(t, cfg, "jobs"), "release-plan"), "steps")
		var script string
		for _, raw := range steps {
			step := asMap(t, raw, "release-plan step")
			if step["name"] == "Synchronize explicit release web assets" {
				script = stringAt(t, step, "run")
			}
		}
		if script == "" {
			t.Fatal("explicit release asset synchronization script is missing")
		}
		for _, tc := range []struct {
			name      string
			failBuild bool
		}{
			{name: "Should check generated assets on a fresh checkout"},
			{name: "Should stop before checking assets when the build fails", failBuild: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				repo := t.TempDir()
				binDir := t.TempDir()
				goStub := `#!/bin/sh
case "$3" in
  webBuild)
    [ "$FAIL_BUILD" != "true" ] || exit 23
    mkdir -p web/dist
    printf '<html>built</html>' > web/dist/index.html
    ;;
  webAssetsCheck)
    echo 'checking generated assets'
    test -s web/dist/index.html
    ;;
  *) exit 24 ;;
esac
`
				if err := os.WriteFile(filepath.Join(binDir, "go"), []byte(goStub), 0o755); err != nil {
					t.Fatalf("write go command fixture: %v", err)
				}
				cmd := exec.CommandContext(t.Context(), "bash", "-c", script)
				cmd.Dir = repo
				cmd.Env = append(os.Environ(), "PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
					"RELEASE_REF_INPUT=main", "FAIL_BUILD="+strconv.FormatBool(tc.failBuild))
				output, err := cmd.CombinedOutput()
				if (err != nil) != tc.failBuild {
					t.Fatalf("asset synchronization error = %v, want failure %t; output: %s", err, tc.failBuild, output)
				}
				if tc.failBuild {
					exitErr, ok := err.(*exec.ExitError)
					if !ok || exitErr.ExitCode() != 23 {
						t.Fatalf("asset synchronization error = %v, want build exit code 23; output: %s", err, output)
					}
				}
				if checked := strings.Contains(string(output), "checking generated assets"); checked == tc.failBuild {
					t.Fatalf("asset check ran = %t, want %t; output: %s", checked, !tc.failBuild, output)
				}
			})
		}
	})

	t.Run("Should derive the next beta from immutable Git and npm versions", func(t *testing.T) {
		t.Parallel()

		repo := t.TempDir()
		binDir := t.TempDir()
		npmStub := `#!/bin/sh
case "$2" in
  @compozy/cli)
    printf '%s\n' '["0.3.0-beta.12","0.3.0-beta.14","0.3.0-preview.1"]'
    ;;
  @compozy/extension-sdk)
    printf '%s\n' '["0.3.0-beta.13","0.3.0-beta.15"]'
    ;;
  @compozy/extension-react)
    echo 'npm error E404 404 Not Found' >&2
    exit 1
    ;;
  @compozy/client)
    if [ "${FAKE_CLIENT_REGISTRY_STATE}" = missing ]; then
      echo 'npm error E404 404 Not Found' >&2
      exit 1
    fi
    if [ "${FAKE_CLIENT_REGISTRY_STATE}" = unavailable ]; then
      echo 'npm error E503 service unavailable' >&2
      exit 1
    fi
    printf '%s\n' '["0.3.0-beta.17"]'
    ;;
  *)
    exit 9
    ;;
esac
`
		if err := os.WriteFile(filepath.Join(binDir, "npm"), []byte(npmStub), 0o755); err != nil {
			t.Fatalf("os.WriteFile(npm stub) error = %v", err)
		}
		manifest := filepath.Join(repo, "package.json")
		if err := os.WriteFile(manifest, []byte("{\"version\":\"0.3.0\"}\n"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(package.json) error = %v", err)
		}
		runReleasePreflightFixtureCommand(t, repo, "git", "init", "--initial-branch=main")
		runReleasePreflightFixtureCommand(t, repo, "git", "config", "user.name", "Compozy Beta Resolver")
		runReleasePreflightFixtureCommand(t, repo, "git", "config", "user.email", "beta-resolver@compozy.com")
		runReleasePreflightFixtureCommand(t, repo, "git", "add", "package.json")
		runReleasePreflightFixtureCommand(
			t,
			repo,
			"git",
			"commit",
			"-m",
			"test: seed beta resolver",
		)
		for _, tag := range []string{"v0.3.0-beta.13", "v0.3.0-beta.14", "v0.3.0-beta.preview"} {
			runReleasePreflightFixtureCommand(t, repo, "git", "tag", tag)
		}

		for _, testCase := range []struct {
			name      string
			state     string
			want      string
			wantError bool
		}{
			{name: "Should include immutable app SDK versions", state: "published", want: "0.3.0-beta.18"},
			{name: "Should allow the first app SDK release", state: "missing", want: "0.3.0-beta.16"},
			{name: "Should reject uncertain app SDK registry state", state: "unavailable", wantError: true,
				want: "could not read published @compozy/client versions"},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()
				cmd := exec.CommandContext(
					t.Context(),
					"bash",
					filepath.Join(root, "scripts", "resolve-auto-beta-version.sh"),
				)
				cmd.Dir = repo
				cmd.Env = append(os.Environ(), "FAKE_CLIENT_REGISTRY_STATE="+testCase.state,
					"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
				output, err := cmd.CombinedOutput()
				if (err != nil) != testCase.wantError {
					t.Fatalf("resolve-auto-beta-version.sh error = %v, output = %s", err, output)
				}
				if testCase.wantError {
					assertContainsText(t, "beta resolver failure", string(output), testCase.want)
				} else if got := strings.TrimSpace(string(output)); got != testCase.want {
					t.Fatalf("resolved beta version = %q, want %q", got, testCase.want)
				}
			})
		}
	})

	t.Run("Should publish automatic stable releases at the release PR version", func(t *testing.T) {
		t.Parallel()

		for _, testCase := range []struct {
			name      string
			version   string
			channel   string
			want      string
			wantError bool
		}{
			{name: "Should publish the plain release PR version", version: "0.4.0", channel: "stable",
				want: "release_version=0.4.0\nrelease_channel=stable"},
			{name: "Should refuse a prerelease package version on the stable channel", version: "0.4.0-beta.1",
				channel: "stable", wantError: true, want: "is not plain SemVer"},
			{name: "Should refuse an unknown automatic channel", version: "0.4.0", channel: "legacy",
				wantError: true, want: "must be stable or beta"},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()
				repo := t.TempDir()
				manifest := fmt.Sprintf("{\"version\":%q}\n", testCase.version)
				if err := os.WriteFile(filepath.Join(repo, "package.json"), []byte(manifest), 0o600); err != nil {
					t.Fatalf("os.WriteFile(package.json) error = %v", err)
				}
				cmd := exec.CommandContext(
					t.Context(),
					"bash",
					filepath.Join(root, "scripts", "resolve-auto-release-identity.sh"),
					testCase.channel,
				)
				cmd.Dir = repo
				output, err := cmd.CombinedOutput()
				if (err != nil) != testCase.wantError {
					t.Fatalf("resolve-auto-release-identity.sh error = %v, output = %s", err, output)
				}
				if testCase.wantError {
					assertContainsText(t, "automatic identity failure", string(output), testCase.want)
				} else if got := strings.TrimSpace(string(output)); got != testCase.want {
					t.Fatalf("automatic identity = %q, want %q", got, testCase.want)
				}
			})
		}
	})

	t.Run("Should reject empty ranges and heading-only release bodies", func(t *testing.T) {
		t.Parallel()

		repo := t.TempDir()
		runReleasePreflightFixtureCommand(t, repo, "git", "init", "--initial-branch=main")
		runReleasePreflightFixtureCommand(t, repo, "git", "config", "user.name", "Compozy Release Body")
		runReleasePreflightFixtureCommand(t, repo, "git", "config", "user.email", "release-body@compozy.com")
		seed := filepath.Join(repo, "release.txt")
		if err := os.WriteFile(seed, []byte("beta 14\n"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(seed) error = %v", err)
		}
		runReleasePreflightFixtureCommand(t, repo, "git", "add", "release.txt")
		runReleasePreflightFixtureCommand(
			t,
			repo,
			"git",
			"commit",
			"-m",
			"test: seed release body",
		)
		runReleasePreflightFixtureCommand(
			t,
			repo,
			"git",
			"tag",
			"v0.3.0-beta.14",
		)
		if err := os.WriteFile(seed, []byte("beta 15\n"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(candidate) error = %v", err)
		}
		runReleasePreflightFixtureCommand(t, repo, "git", "add", "release.txt")
		runReleasePreflightFixtureCommand(
			t,
			repo,
			"git",
			"commit",
			"-m",
			"fix: validate release body",
		)

		validator := filepath.Join(root, "scripts", "validate-release-body.sh")
		body := filepath.Join(repo, "body.md")
		validBody := "## 0.3.0-beta.15 - 2026-08-13\n\n" +
			"### Bug Fixes\n\n" +
			"- Validate release body\n"
		if err := os.WriteFile(body, []byte(validBody), 0o600); err != nil {
			t.Fatalf("os.WriteFile(valid body) error = %v", err)
		}
		run := func(gitRange string) ([]byte, error) {
			cmd := exec.CommandContext(
				t.Context(),
				"bash",
				validator,
				"v0.3.0-beta.15",
				gitRange,
				"false",
				body,
			)
			cmd.Dir = repo
			return cmd.CombinedOutput()
		}
		if output, err := run("v0.3.0-beta.14..HEAD"); err != nil {
			t.Fatalf("valid release body error = %v, output = %s", err, output)
		}
		output, err := run("")
		if err == nil {
			t.Fatalf("empty release range unexpectedly passed: %s", output)
		}
		assertContainsText(t, "release body validator", string(output), "non-initial release must include a Git range")

		if err := os.WriteFile(body, []byte("## 0.3.0-beta.15 - 2026-08-13\n"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(heading-only body) error = %v", err)
		}
		output, err = run("v0.3.0-beta.14..HEAD")
		if err == nil {
			t.Fatalf("heading-only release body unexpectedly passed: %s", output)
		}
		assertContainsText(t, "release body validator", string(output), "release body contains no changelog entries")
	})
}

// TestDesktopReleaseWorkflowFailsClosedAndPublishesDraftLast protects release routing,
// signed artifact custody, and the order of draft publication and public installation.
func TestDesktopReleaseWorkflowFailsClosedAndPublishesDraftLast(t *testing.T) {
	t.Parallel()

	root := findRepoRootForReleaseConfigTest(t)
	workflow := readTextFile(t, root, filepath.Join(".github", "workflows", "release.yml"))
	setupNode := readTextFile(t, root, filepath.Join(".github", "actions", "setup-node", "action.yml"))
	gitignore := readTextFile(t, root, ".gitignore")
	goreleaserData, err := os.ReadFile(filepath.Join(root, ".goreleaser.yml"))
	if err != nil {
		t.Fatalf("os.ReadFile(.goreleaser.yml) error = %v", err)
	}
	goreleaser := parseYAMLMap(t, goreleaserData, ".goreleaser.yml")
	release := mapAt(t, goreleaser, "release")
	checksum := mapAt(t, goreleaser, "checksum")

	t.Run("Should reject an obsolete cask at planning and before formula publication", func(t *testing.T) {
		t.Parallel()

		jobs := mapAt(t, parseYAMLMap(t, []byte(workflow), "release.yml"), "jobs")
		for _, tc := range []struct{ job, condition string }{
			{"release-plan", "steps.plan.outputs.homebrew_skip_upload == 'false' && !inputs.windows_signing_check && !inputs.macos_signing_check"},
			{"npm-publish", "needs.release-plan.outputs.homebrew_skip_upload == 'false'"},
		} {
			t.Run(tc.job, func(t *testing.T) {
				t.Parallel()

				steps := sliceAt(t, mapAt(t, jobs, tc.job), "steps")
				var script string
				for i, raw := range steps {
					step := asMap(t, raw, tc.job)
					if step["name"] != "Reject obsolete Homebrew cask" {
						continue
					}
					if i == 0 {
						t.Fatal("the tap must be present before the cask check")
					}
					if tc.job == "npm-publish" && (i+1 >= len(steps) ||
						asMap(t, steps[i+1], "formula step")["name"] != "Publish Homebrew formula after the GitHub release") {
						t.Fatal("the cask check must precede formula publication")
					}
					checkout := asMap(t, steps[i-1], "tap checkout")
					with := mapAt(t, checkout, "with")
					assertEqualString(t, "tap repository", stringAt(t, with, "repository"), "compozy/homebrew-compozy")
					assertEqualString(t, "tap checkout", stringAt(t, checkout, "if"), tc.condition)
					assertEqualString(t, "cask check", stringAt(t, step, "if"), tc.condition)
					script = stringAt(t, step, "run")
				}
				if script == "" {
					t.Fatal("Homebrew cask check is missing")
				}
				repo := t.TempDir()
				cask := filepath.Join(repo, ".release-homebrew", "Casks", "compozy.rb")
				if err := os.MkdirAll(filepath.Dir(cask), 0o755); err != nil {
					t.Fatal(err)
				}
				run := func(wantBlocked bool) {
					t.Helper()
					cmd := exec.CommandContext(t.Context(), "bash", "-c", script)
					cmd.Dir = repo
					out, err := cmd.CombinedOutput()
					if (err != nil) != wantBlocked {
						t.Fatalf("cask check error = %v, want blocked = %t: %s", err, wantBlocked, out)
					}
					if wantBlocked {
						assertContainsText(t, "cask rejection", string(out), "obsolete CompozyOS cask")
					}
				}
				run(false)
				if err := os.WriteFile(cask, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				run(true)
				if err := os.Remove(cask); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("missing.rb", cask); err != nil {
					t.Fatal(err)
				}
				run(true)
			})
		}
	})

	t.Run("Should keep release merges out of PR creation and cancellable pushes", func(t *testing.T) {
		t.Parallel()

		// Workflow expressions are the release routing contract. YAML aliases cannot
		// substitute subexpressions, so compare every consumer to one predicate.
		cfg := parseYAMLMap(t, []byte(workflow), "release.yml")
		jobs := mapAt(t, cfg, "jobs")
		concurrency := mapAt(t, cfg, "concurrency")
		pullRequest := mapAt(t, mapAt(t, cfg, "on"), "pull_request")
		if !stringSliceContains(sliceAt(t, pullRequest, "types"), "labeled") {
			t.Fatal("pull request label changes must evaluate the full integration opt-in")
		}
		const subject = "github.event.head_commit.message"
		const current = "(startsWith(" + subject + ", 'build: release ') || " +
			"startsWith(" + subject + ", 'build: prepare release '))"
		const publishingPush = "(github.event_name == 'push' && (" +
			"startsWith(" + subject + ", 'release:') || " +
			"startsWith(" + subject + ", 'ci(release):') || " +
			"startsWith(" + subject + ", 'build: release ') || " +
			"startsWith(" + subject + ", 'build: prepare release ')))"
		const publishing = "(" + publishingPush + " || (github.event_name == 'workflow_dispatch' && " +
			"!inputs.windows_signing_check && !inputs.macos_signing_check))"
		assertEqualString(t, "publication concurrency group", stringAt(t, concurrency, "group"),
			"${{ github.workflow }}-${{ "+publishing+" && 'release-publish' || "+
				"inputs.windows_signing_check && 'release-windows-signing-check' || "+
				"inputs.macos_signing_check && format('release-macos-signing-check-{0}', inputs.release_version) || "+
				"github.event_name == 'pull_request' && github.event.action == 'labeled' && "+
				"github.event.label.name != 'ci:full' && format('release-ignored-label-{0}', github.run_id) || "+
				"format('release-{0}-{1}', github.ref, github.event_name) }}")
		assertEqualString(t, "publication cancellation", stringAt(t, concurrency, "cancel-in-progress"),
			"${{ !"+publishing+" }}")
		const mainPush = "github.event_name == 'push' && github.ref == 'refs/heads/main'"
		const routinePush = mainPush + " && !startsWith(" + subject + ", 'release:') && " +
			"!startsWith(" + subject + ", 'ci(release):') && !" + current
		const selectedPullRequest = "github.event_name == 'pull_request' && " +
			"(github.event.action != 'labeled' || github.event.label.name == 'ci:full')"
		const releasePullRequest = selectedPullRequest + " && " +
			"(startsWith(github.event.pull_request.title, 'build: release ') || " +
			"startsWith(github.base_ref, 'release/v'))"
		conditions := map[string]string{
			"release-pr": "(" + routinePush + " && " +
				"!startsWith(" + subject + ", 'Merge pull request') && " +
				"github.event.head_commit.author.name != 'github-actions[bot]')",
			"dry-run-identity":    releasePullRequest,
			"dry-run":             releasePullRequest,
			"desktop-dry-run":     releasePullRequest,
			"e2e-nightly":         releasePullRequest,
			"e2e-desktop-nightly": releasePullRequest,
			"integration":         releasePullRequest,
			"release-plan": "github.event_name == 'workflow_dispatch' || (" + mainPush +
				" && " + current + " && " +
				"(vars.RELEASE_AUTO_CHANNEL == 'stable' || vars.RELEASE_AUTO_CHANNEL == 'beta'))",
		}
		for job, want := range conditions {
			// Actions string literals use single quotes (doubled quotes escape a quote).
			// Normalize only the alternating unquoted segments, preserving literal bytes.
			parts := strings.Split(strings.TrimSpace(stringAt(t, mapAt(t, jobs, job), "if")), "'")
			for i := 0; i < len(parts); i += 2 {
				parts[i] = strings.ReplaceAll(parts[i], "\n", " ")
				for strings.Contains(parts[i], "  ") {
					parts[i] = strings.ReplaceAll(parts[i], "  ", " ")
				}
			}
			condition := strings.Join(parts, "'")
			assertEqualString(t, job+" routing condition", condition, want)
		}
	})

	t.Run("Should restrict write access to publication jobs", func(t *testing.T) {
		t.Parallel()
		cfg := parseYAMLMap(t, []byte(workflow), "release.yml")
		for scope, level := range mapAt(t, cfg, "permissions") {
			if level != "read" {
				t.Errorf("workflow grants %s: %v", scope, level)
			}
		}
		writes := map[string][]string{
			"release-pr":       {"contents", "pull-requests", "issues"},
			"release":          {"contents", "id-token"},
			"desktop-publish":  {"contents"},
			"desktop-finalize": {"contents"},
			"npm-publish":      {"id-token"},
		}
		for name, raw := range mapAt(t, cfg, "jobs") {
			job := asMap(t, raw, name)
			scopes, _ := job["permissions"].(map[string]any)
			if name == "release-preflight" && (len(scopes) != 1 || scopes["contents"] != "read") {
				t.Errorf("preflight permissions = %v, want only contents: read", scopes)
			}
			for scope, level := range scopes {
				if level == "write" && !slices.Contains(writes[name], scope) {
					t.Errorf("%s grants %s: write", name, scope)
				}
			}
			for _, scope := range writes[name] {
				if scopes[scope] != "write" {
					t.Errorf("%s needs %s: write", name, scope)
				}
			}
		}
		for _, section := range [][2]string{
			{"dry-run", "desktop-dry-run"}, {"release-preflight", "release"}, {"cli-public-install-smoke", "npm-publish"},
		} {
			job := workflowJobSection(t, workflow, section[0], section[1])
			assertNotContainsText(t, section[0], job, "secrets.RELEASE_TOKEN")
		}
		// The read-only token cannot write the PR comment that releasepr sends from GitHub Actions.
		dryRunJob := workflowJobSection(t, workflow, "dry-run", "desktop-dry-run")
		assertContainsText(t, "dry-run without a PR comment", dryRunJob,
			`run: GITHUB_ACTIONS=false go run "${{ env.PR_RELEASE_MODULE }}" dry-run --ci-output`)
	})

	t.Run("Should keep desktop artifacts in the signed draft before public installation", func(t *testing.T) {
		t.Parallel()

		if got, ok := release["draft"].(bool); !ok || !got {
			t.Fatalf("release.draft = %#v, want true", release["draft"])
		}
		preflightJob := workflowJobSection(t, workflow, "release-preflight", "release")
		for _, required := range []string{
			"needs: release-plan",
			"!inputs.windows_signing_check && !inputs.macos_signing_check &&",
			"needs.release-plan.result == 'success'",
			"- *run-release-preflight",
			"run: make codegen-check",
		} {
			assertContainsText(t, "release preflight custody gate", preflightJob, required)
		}
		releaseJob := workflowJobSection(t, workflow, "release", "desktop-compatibility")
		for _, required := range []string{
			"needs: [release-plan, release-preflight, desktop-compatibility, desktop-build, desktop-smoke]",
			"needs.release-preflight.result == 'success'",
			"name: Download exact desktop release inventory",
			"name: Produce and validate desktop compatibility assets",
			"run: *validate-desktop-release-inventory",
			"name: Prepare release artifacts without publication",
			"name: Isolate npm CLI package from GitHub draft",
			"name: Stage GitHub draft without publishing npm",
			"args: publish --dist=.release-dist/release",
			"GORELEASER_PUBLISH_NPM: \"false\"",
			"path: .release-dist/npm/@compozy/cli/*",
		} {
			assertContainsText(t, "release job custody graph", releaseJob, required)
		}
		publisherJob := workflowJobSection(t, workflow, "desktop-publish", "desktop-smoke")
		assertContainsText(
			t,
			"desktop publisher dependencies",
			publisherJob,
			"needs: [release-plan, release, desktop-build, desktop-finalize]",
		)
		finalizerJob := workflowJobSection(t, workflow, "desktop-finalize", "cli-public-install-smoke")
		assertContainsText(
			t,
			"desktop finalizer dependencies",
			finalizerJob,
			"needs: [release-plan, release]",
		)
		assertContainsText(
			t,
			"GitHub finalizer",
			finalizerJob,
			"name: Publish GitHub release before downstream package managers",
		)
		assertContainsText(t, "GitHub finalizer", finalizerJob, "-F draft=false")
		cliSmokeJob := workflowJobSection(t, workflow, "cli-public-install-smoke", "npm-publish")
		assertContainsText(
			t,
			"public CLI smoke",
			cliSmokeJob,
			"needs: [release-plan, release, desktop-finalize, desktop-publish]",
		)
		assertContainsText(t, "public CLI smoke", cliSmokeJob, "smoke-public-cli-package.sh")
		assertContainsText(t, "Windows npm smoke", cliSmokeJob, "runner: windows-latest")
		assertContainsText(t, "release wrapper", workflow, "node \"$RUNNER_TEMP/fix-npm-cli-wrapper.mjs\"")
		npmPublishJob := workflowJobSection(t, workflow, "npm-publish", "")
		assertContainsText(t, "npm publisher", npmPublishJob, "name: Publish verified CLI package")
		assertContainsText(t, "npm publisher", npmPublishJob, "needs.installer-smoke.result == 'success'")
		installer := workflowJobSection(t, workflow, "installer-smoke", "npm-publish")
		assertContainsText(t, "installer smoke", installer, "/releases/download/${RELEASE_TAG}/install.sh")
		assertContainsText(t, "installer smoke", installer, "--skip-bootstrap")
		assertContainsText(t, "installer smoke", installer, "needs.desktop-publish.result == 'success'")
		assertContainsText(t, "formula smoke", workflow, `brew install --formula "${tap}/compozy"`)
		dryRunJob := workflowJobSection(t, workflow, "dry-run", "desktop-dry-run")
		assertContainsText(t, "shared desktop staging", dryRunJob, "run: &validate-desktop-release-inventory |")
		assertContainsText(t, "shared desktop custody", dryRunJob,
			`cp ".artifacts/desktop-build/${artifact}" ".artifacts/desktop/${artifact}"`)
		assertContainsText(t, "dry-run npm", dryRunJob, "npm-version: ${{ env.NPM_VERSION }}")
		assertContainsText(t, "npm publisher", npmPublishJob, "npm-version: ${{ env.NPM_VERSION }}")
		if got := strings.Count(workflow, "npm-version: ${{ env.NPM_VERSION }}"); got != 2 {
			t.Fatalf("trusted-publishing npm setup count = %d, want dry-run and npm publisher", got)
		}
		for _, required := range []string{
			"id-token: write",
			"NPM_VERSION: \"11.9.0\"",
			"name: Verify npm trusted publishing prerequisites",
			`"${NODE_AUTH_TOKEN:-}" != "XXXXX-XXXXX-XXXXX-XXXXX"`,
		} {
			assertContainsText(t, "npm trusted publisher", workflow, required)
		}
		for _, forbidden := range []string{
			"secrets.NPM_TOKEN",
			"npm whoami",
		} {
			assertNotContainsText(t, "npm token publisher", workflow, forbidden)
		}
		for _, required := range []string{
			"npm-version:",
			"name: Install pinned npm",
			`run: npm install --global "npm@${NPM_VERSION}"`,
		} {
			assertContainsText(t, "npm setup action", setupNode, required)
		}
		assertContainsText(t, "isolated release staging ignore", gitignore, ".release-dist/")
		assertEqualString(t, "checksum.algorithm", stringAt(t, checksum, "algorithm"), "sha256")

		checksumFiles := sliceAt(t, checksum, "extra_files")
		if len(checksumFiles) != 10 {
			t.Fatalf("checksum.extra_files length = %d, want ten desktop compatibility inputs", len(checksumFiles))
		}
		releaseFiles := sliceAt(t, release, "extra_files")
		if len(releaseFiles) != 11 {
			t.Fatalf("release.extra_files length = %d, want installer plus ten desktop inputs", len(releaseFiles))
		}
		for _, required := range []string{
			"./.artifacts/desktop/CompozyOS-*-mac-arm64.dmg",
			"./.artifacts/desktop/CompozyOS-*-mac-arm64.zip",
			"./.artifacts/desktop/CompozyOS-*-mac-x64.dmg",
			"./.artifacts/desktop/CompozyOS-*-mac-x64.zip",
			"./.artifacts/desktop/CompozyOS-*-linux-x64.AppImage",
			"./.artifacts/desktop/CompozyOS-*-linux-x64.deb",
			"./.artifacts/desktop/CompozyOS-*-linux-x64.pacman",
			"./.artifacts/desktop/CompozyOS-*-win-x64.exe",
			"./.artifacts/desktop/CompozyOS-*-win-x64.exe.blockmap",
			"./.artifacts/desktop/compat.json",
		} {
			assertExtraFileGlob(t, "checksum.extra_files", checksumFiles, required)
			assertReleaseExtraFile(t, releaseFiles, required, "")
		}
	})

	for _, tc := range []struct {
		name    string
		program string
	}{
		{"Should invoke the installed CLI through its canonical version command", "compozy"},
		{"Should keep the Windows program when Git Bash resolves its name without the extension", "compozy.exe"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			const releaseVersion = "0.3.0-beta.16"
			fixtureRoot := t.TempDir()
			packageRoot := filepath.Join(fixtureRoot, "package")
			binDir := filepath.Join(packageRoot, "bin")
			if err := os.MkdirAll(binDir, 0o755); err != nil {
				t.Fatalf("os.MkdirAll(bin) error = %v", err)
			}
			packageJSON := fmt.Sprintf(`{
  "name": "@compozy/cli",
  "version": %q,
  "bin": { "compozy": %q }
}
`,
				releaseVersion,
				"bin/"+tc.program,
			)
			if err := os.WriteFile(filepath.Join(packageRoot, "package.json"), []byte(packageJSON), 0o600); err != nil {
				t.Fatalf("os.WriteFile(package.json) error = %v", err)
			}
			fixtureCLI := `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >>"${FAKE_COMPOZY_CALLS:?}"
if [[ "$#" != "1" || "$1" != "version" ]]; then
  exit 1
fi
printf 'compozy %s\n' "${FAKE_COMPOZY_VERSION:?}"
`
			if err := os.WriteFile(filepath.Join(binDir, tc.program), []byte(fixtureCLI), 0o755); err != nil {
				t.Fatalf("os.WriteFile(compozy fixture) error = %v", err)
			}
			if tc.program == "compozy.exe" {
				// The extensionless file stands in for the name that Git Bash resolves to the program.
				for path, content := range map[string]string{
					filepath.Join(binDir, "compozy"):     fixtureCLI,
					filepath.Join(packageRoot, "lib.js"): "",
				} {
					if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
						t.Fatalf("os.WriteFile(%s) error = %v", path, err)
					}
				}
			}
			callsPath := filepath.Join(fixtureRoot, "calls.txt")
			cmd := exec.CommandContext(
				t.Context(),
				"bash",
				filepath.Join(root, "scripts", "smoke-public-cli-package.sh"),
				packageRoot,
				releaseVersion,
			)
			cmd.Env = append(
				os.Environ(),
				"FAKE_COMPOZY_CALLS="+callsPath,
				"FAKE_COMPOZY_VERSION="+releaseVersion,
				"RUNNER_TEMP="+t.TempDir(),
			)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("smoke-public-cli-package.sh error = %v, output = %s", err, output)
			}
			assertContainsText(t, "public CLI package smoke", string(output), "public CLI package smoke: PASS")
			calls, err := os.ReadFile(callsPath)
			if err != nil {
				t.Fatalf("os.ReadFile(calls) error = %v", err)
			}
			if got := strings.TrimSpace(string(calls)); got != "version\nversion" {
				t.Fatalf("CLI invocations = %q, want one version call per installation mode", got)
			}
		})
	}

	t.Run("Should build the exact Electron shipping matrix", func(t *testing.T) {
		t.Parallel()

		for _, required := range []string{
			"name: Resolve Desktop Compatibility",
			"needs: [release-plan, desktop-compatibility]",
			"COMPOZY_MIN_APP_VERSION: ${{ needs.desktop-compatibility.outputs.min_app_version }}",
			"matrix: &desktop-release-matrix",
			`"id":"macos-arm64","runner":"macos-15","platform":"mac","arch":"arm64"`,
			`"id":"macos-x64","runner":"macos-15-intel","platform":"mac","arch":"x64"`,
			`"id":"linux","runner":"ubuntu-22.04","platform":"linux","arch":"x64"`,
			`vars.WINDOWS_DESKTOP_RELEASE == 'true' &&`,
			`"id":"windows","runner":"windows-latest","platform":"win","arch":"x64"`,
			"bun run --cwd desktop electron-builder",
			"--publish never",
			"release:collect",
		} {
			assertContainsText(t, "Electron release matrix", workflow, required)
		}
		if got := strings.Count(workflow, "bun run --cwd desktop electron-builder"); got != 2 {
			t.Fatalf("electron-builder invocation count = %d, want dry-run and production", got)
		}
		productionBuild := workflowJobSection(t, workflow, "desktop-build", "desktop-publish")
		assertContainsText(t, "production Electron builder", productionBuild, "bun run --cwd desktop electron-builder")
		assertNotContainsText(t, "unlocked Electron builder", workflow, "bunx")
		assertContainsText(t, "production Electron publish suppression", productionBuild, "--publish never")
	})

	t.Run("Should verify macOS or Windows signing without staging a release", func(t *testing.T) {
		t.Parallel()

		matrix := workflowJobSection(t, workflow, "desktop-dry-run", "desktop-dry-run-smoke")
		assertContainsText(t, "Windows signing check excludes macOS", matrix,
			"fromJSON(format('[{0}{1}{2}{3}]',\n            !inputs.windows_signing_check &&\n"+
				"            '{\"name\":\"macOS arm64\"")
		assertContainsText(t, "signing checks exclude macOS x64 and Linux", matrix,
			"!inputs.windows_signing_check && !inputs.macos_signing_check &&\n            ',{\"name\":\"macOS x64\"")
		assertContainsText(
			t,
			"Windows signing check ignores the release gate, and the macOS check excludes Windows",
			matrix,
			"!inputs.macos_signing_check && "+
				"(inputs.windows_signing_check || vars.WINDOWS_DESKTOP_RELEASE == 'true') &&",
		)
		plan := workflowJobSection(t, workflow, "release-plan", "release-preflight")
		assertContainsText(t, "signing checks skip branch synchronization", plan,
			"if: github.event_name == 'workflow_dispatch' && "+
				"!inputs.windows_signing_check && !inputs.macos_signing_check")
		assertContainsText(t, "signing checks do not persist checkout credentials", plan,
			"persist-credentials: ${{ !inputs.windows_signing_check && !inputs.macos_signing_check }}")
		assertContainsText(t, "signing checks do not use the release token for the checkout", plan,
			"token: ${{ (inputs.windows_signing_check || inputs.macos_signing_check) && github.token || "+
				"secrets.RELEASE_TOKEN }}")
		const skipped = "if: |\n      !inputs.windows_signing_check && !inputs.macos_signing_check &&"
		preflight := workflowJobSection(t, workflow, "release-preflight", "release")
		assertContainsText(t, "signing checks skip release preflight", preflight, skipped)
		releaseJob := workflowJobSection(t, workflow, "release", "desktop-compatibility")
		assertContainsText(t, "signing checks skip production staging", releaseJob, skipped)
		build := workflowJobSection(t, workflow, "desktop-build", "desktop-publish")
		for _, required := range []string{
			"matrix: *desktop-release-matrix",
			"if: inputs.desktop_artifacts_run_id != '' && " +
				"!inputs.windows_signing_check && !inputs.macos_signing_check",
			"name: Verify Windows Authenticode signatures",
			"$signature = Get-AuthenticodeSignature -FilePath $file",
			"$signature.Status -ne 'Valid'",
			"$signature.SignerCertificate.GetNameInfo($nameType, $false) -cne $env:AZURE_PUBLISHER_NAME",
			"!$signature.TimeStamperCertificate",
			"name: Verify macOS provenance and updater archive",
			"name: Upload exact desktop artifacts\n" +
				"        if: ${{ !inputs.windows_signing_check && !inputs.macos_signing_check }}",
			"name: Upload the macOS signing check bundle\n        if: ${{ inputs.macos_signing_check }}",
			"name: macos-signing-check-${{ needs.release-plan.outputs.release_version }}",
			"name: Open the signed macOS app\n        if: ${{ inputs.macos_signing_check }}",
			"bash scripts/smoke-desktop-release-artifact.sh",
		} {
			assertContainsText(t, "signing checks build and verify fresh artifacts", build, required)
		}
		smoke := workflowJobSection(t, workflow, "desktop-smoke", "desktop-finalize")
		assertContainsText(t, "signing checks skip the smoke job that requires the release artifact", smoke, skipped)
	})

	t.Run("Should stamp dry-run desktop bundles with the prospective release identity", func(t *testing.T) {
		t.Parallel()

		identityJob := workflowJobSection(t, workflow, "dry-run-identity", "dry-run")
		for _, required := range []string{
			"release_version: ${{ steps.identity.outputs.release_version }}",
			"release_channel: ${{ steps.identity.outputs.release_channel }}",
			"RELEASE_AUTO_CHANNEL: ${{ vars.RELEASE_AUTO_CHANNEL }}",
			`scripts/resolve-auto-release-identity.sh "${RELEASE_AUTO_CHANNEL}" >>"${GITHUB_OUTPUT}"`,
		} {
			assertContainsText(t, "dry-run release identity", identityJob, required)
		}

		const sharedVersion = "${{ needs.dry-run-identity.outputs.release_version }}"
		dryRunJob := workflowJobSection(t, workflow, "dry-run", "desktop-dry-run")
		assertContainsText(
			t,
			"release dry-run identity and integration dependencies",
			dryRunJob,
			"needs: [dry-run-identity, integration, desktop-dry-run]",
		)
		assertContainsText(t, "release dry-run version", dryRunJob, "DRY_RUN_VERSION: "+sharedVersion)
		assertContainsText(t, "release dry-run plan version", dryRunJob, `--version "${DRY_RUN_VERSION}"`)

		desktopBuildJob := workflowJobSection(t, workflow, "desktop-dry-run", "desktop-dry-run-smoke")
		assertContainsText(t, "desktop dry-run dependency", desktopBuildJob, "needs: dry-run-identity")
		assertContainsText(t, "desktop dry-run builder version", desktopBuildJob, "--version "+sharedVersion)
		assertContainsText(
			t,
			"desktop dry-run runtime version",
			desktopBuildJob,
			"COMPOZY_RELEASE_VERSION: "+sharedVersion,
		)
		assertNotContainsText(t, "desktop dry-run build", desktopBuildJob, "0.0.0-beta.0")

		desktopSmokeJob := workflowJobSection(t, workflow, "desktop-dry-run-smoke", "e2e-nightly")
		assertContainsText(
			t,
			"desktop dry-run smoke dependencies",
			desktopSmokeJob,
			"needs: [dry-run-identity, desktop-dry-run]",
		)
		assertContainsText(t, "desktop dry-run smoke artifact version", desktopSmokeJob, sharedVersion)
		assertNotContainsText(t, "desktop dry-run smoke", desktopSmokeJob, "0.0.0-beta.0")
		channel := "RELEASE_CHANNEL: ${{ needs.dry-run-identity.outputs.release_channel }}"
		if count := strings.Count(desktopSmokeJob, channel); count != 2 {
			t.Fatalf("dry-run smoke channel bindings = %d, want 2", count)
		}
	})

	t.Run("Should fail closed on signing and prove macOS provenance", func(t *testing.T) {
		t.Parallel()

		start := strings.Index(workflow, "  desktop-build:")
		end := strings.Index(workflow, "  desktop-publish:")
		if start == -1 || end == -1 || start >= end {
			t.Fatal("release workflow is missing the production desktop build")
		}
		build := workflow[start:end]
		preflight := strings.Index(build, "name: Assert and stage macOS signing material")
		bundle := strings.Index(build, "name: Build signed desktop bundle")
		if preflight == -1 || bundle == -1 || preflight > bundle {
			t.Fatal("macOS signing preflight must run before electron-builder")
		}
		for _, required := range []string{
			"CSC_LINK_VALUE",
			"CSC_KEY_PASSWORD_VALUE",
			"APPLE_ID_VALUE: ${{ secrets.APPLE_ID }}",
			"APPLE_APP_SPECIFIC_PASSWORD_VALUE: ${{ secrets.APPLE_PASSWORD }}",
			"APPLE_TEAM_ID_VALUE: ${{ secrets.APPLE_TEAM_ID }}",
			"printf 'APPLE_ID=%s\\n'",
			"printf 'APPLE_APP_SPECIFIC_PASSWORD=%s\\n'",
			"printf 'APPLE_TEAM_ID=%s\\n'",
			"codesign --verify --deep --strict",
			"spctl --assess --type execute",
			"release:finalize-mac",
			`".artifacts/builder/latest-mac.yml"`,
			"release:verify-mac-zip",
			"name: Verify the macOS bridge in the updater ZIP\n        if: matrix.platform == 'mac'",
			`bash desktop/scripts/verify-mac-bridge.sh "${unpacked}/CompozyOS.app"`,
			"--notarize ${{ matrix.platform == 'mac' }}",
		} {
			assertContainsText(t, "macOS provenance lane", build, required)
		}
		bridge := strings.Index(build, "bash desktop/scripts/verify-mac-bridge.sh")
		if bridge < strings.Index(build, "name: Verify reused artifact version") ||
			bridge >= strings.Index(build, "name: Upload exact desktop artifacts") ||
			bridge >= strings.Index(build, "name: Upload the macOS signing check bundle") {
			t.Fatal("both uploads must follow the bridge check for new and reused archives")
		}
		assertNotContainsText(t, "platform-scoped notarization", build, "--notarize true")

		config := strings.Index(build, "name: Generate release builder configuration")
		profile := strings.Index(build, "APPLE_PROVISIONING_PROFILE: ${{ matrix.platform == 'mac' && "+
			"secrets.APPLE_PROVISIONING_PROFILE || '' }}")
		if config == -1 || profile < config || profile > bundle {
			t.Fatal("the provisioning profile must be checked in the configuration step, before electron-builder")
		}
		if got := strings.Count(workflow, "secrets.APPLE_PROVISIONING_PROFILE"); got != 1 {
			t.Fatalf("provisioning profile secret references = %d, want only the configuration step", got)
		}
	})

	t.Run("Should smoke every package before staging the draft", func(t *testing.T) {
		t.Parallel()

		smoke := workflowJobSection(t, workflow, "desktop-smoke", "desktop-finalize")
		channel := "RELEASE_CHANNEL: ${{ needs.release-plan.outputs.desktop_channel }}"
		if got := strings.Count(smoke, channel); got != 2 {
			t.Fatalf("desktop smoke channel bindings = %d, want both provision and extraction to use the app feed", got)
		}
		assertNotContainsText(t, "desktop smoke publication channel", smoke,
			"RELEASE_CHANNEL: ${{ needs.release-plan.outputs.release_channel }}")

		for _, required := range []string{
			"needs: [release-plan, desktop-build]",
			"matrix: *desktop-release-matrix",
			"SMOKE_ARTIFACT: .artifacts/desktop/CompozyOS-${{ needs.release-plan.outputs.release_version }}-${{ matrix.platform }}-${{ matrix.arch }}.${{ matrix.extension }}",
			"bash \"${RUNNER_TEMP}/smoke-desktop-release-artifact.sh\"",
			"\"${RELEASE_VERSION}\"",
			"desktop-release-smoke-${{ matrix.id }}-diagnostics",
		} {
			assertContainsText(t, "packaged Electron smoke", workflow, required)
		}
	})

	t.Run("Should advance the channel only after public asset verification", func(t *testing.T) {
		t.Parallel()

		start := strings.Index(workflow, "  desktop-publish:")
		end := strings.Index(workflow, "  desktop-smoke:")
		if start == -1 || end == -1 || start >= end {
			t.Fatal("release workflow is missing the desktop channel publisher")
		}
		publisher := workflow[start:end]
		for _, required := range []string{
			"needs: [release-plan, release, desktop-build, desktop-finalize]",
			"group: desktop-channel-${{ needs.release-plan.outputs.release_channel }}",
			"cancel-in-progress: false",
			"name: Download signed compatibility catalog",
			"--pattern checksums.txt",
			"--pattern compat.json",
			"release:prepare-channel",
			"https://github.com/${GITHUB_REPOSITORY}/releases/download/v${version}",
			"go run ./cmd/compozy-desktop-release publish",
			"-o json",
			"--operation-id \"desktop-release-${RELEASE_VERSION}-publish\"",
			"--channel \"${RELEASE_CHANNEL}\"",
			".operation == \"publish\"",
			".audit_commit == .channel_ref_after",
			"expected_inventory=10",
			"expected_inventory=8",
			".verified_inventory | length == $expected",
			"already_completed",
		} {
			assertContainsText(t, "channel authority lane", publisher, required)
		}
		assertNotContainsText(t, "stable operation identity", publisher, "GITHUB_RUN_ATTEMPT")
	})

	t.Run("Should bind the recovered npm launcher to the original signed archives", func(t *testing.T) {
		t.Parallel()

		cfg := parseYAMLMap(t, []byte(workflow), "release workflow")
		steps := sliceAt(t, mapAt(t, mapAt(t, cfg, "jobs"), "release"), "steps")
		var script string
		for _, raw := range steps {
			step := asMap(t, raw, "release step")
			if step["name"] == "Restore signed archive checksums for npm recovery" {
				assertEqualString(
					t,
					"recovery condition",
					stringAt(t, step, "if"),
					"steps.publication.outputs.stage_release != 'true' && steps.publication.outputs.cli_state == 'missing'",
				)
				script = stringAt(t, step, "run")
			}
		}
		if script == "" {
			t.Fatal("npm recovery step is missing")
		}

		const cosign = `#!/usr/bin/env bash
set -eu
[[ "$1" == verify-blob && "$2" == "$CHECKSUMS" ]]
[[ "$3" == --bundle && "$4" == "$CHECKSUMS.sigstore.json" ]]
[[ "$5" == --certificate-identity && "$6" == "https://github.com/compozy/compozy/.github/workflows/release.yml@refs/heads/main" ]]
[[ "$7" == --certificate-oidc-issuer && "$8" == "https://token.actions.githubusercontent.com" ]]
[[ "$(cat "$4")" == valid ]]
`
		const archive = "compozy_darwin_arm64.tar.gz"
		const prefix = "https://github.com/compozy/compozy/releases/download/v1.2.3/"
		original := strings.Repeat("a", 64)
		rebuilt := strings.Repeat("b", 64)
		entry := original + "  " + archive + "\n"

		for _, tc := range []struct {
			name, signed, signature, url string
			wantErr                      bool
		}{
			{"Should use the original digest", entry, "valid", prefix + archive, false},
			{"Should reject a different release", entry, "valid", prefix + "wrong.tar.gz", true},
			{"Should reject missing archive digests", original + "  other.tar.gz\n", "valid", prefix + archive, true},
			{"Should reject duplicate archive digests", entry + entry, "valid", prefix + archive, true},
			{"Should reject unsigned checksums", entry, "invalid", prefix + archive, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				pkg := filepath.Join(dir, ".release-dist", "npm", "@compozy", "cli", "package.json")
				if err := os.MkdirAll(filepath.Dir(pkg), 0o755); err != nil {
					t.Fatal(err)
				}
				manifest := fmt.Sprintf(`{"archives":{"darwin-arm64":{"name":%q,"url":%q,"checksum":{"digest":%q}}}}`,
					archive, tc.url, rebuilt)
				checksums := filepath.Join(dir, "checksums.txt")
				for path, contents := range map[string]string{
					filepath.Join(dir, "cosign"): cosign, pkg: manifest, checksums: tc.signed,
					checksums + ".sigstore.json": tc.signature,
				} {
					if err := os.WriteFile(path, []byte(contents), 0o700); err != nil {
						t.Fatal(err)
					}
				}
				cmd := exec.CommandContext(t.Context(), "bash", "-c", script)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(),
					"CHECKSUMS="+checksums, "GITHUB_REPOSITORY=compozy/compozy", "RELEASE_TAG=v1.2.3",
					"PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
				output, err := cmd.CombinedOutput()
				if (err != nil) != tc.wantErr {
					t.Fatalf("recovery error = %v, want failure = %t: %s", err, tc.wantErr, output)
				}
				data, err := os.ReadFile(pkg)
				if err != nil {
					t.Fatal(err)
				}
				if tc.wantErr {
					assertEqualString(t, "unchanged npm manifest", string(data), manifest)
					return
				}
				archives := mapAt(t, parseYAMLMap(t, data, "package.json"), "archives")
				mac := mapAt(t, archives, "darwin-arm64")
				assertEqualString(t, "release URL", stringAt(t, mac, "url"), tc.url)
				assertEqualString(t, "signed digest", stringAt(t, mapAt(t, mac, "checksum"), "digest"), original)
			})
		}
	})

	t.Run("Should isolate the prepared npm CLI package from the GitHub draft", func(t *testing.T) {
		t.Parallel()

		cfg := parseYAMLMap(t, []byte(workflow), "release workflow")
		steps := sliceAt(t, mapAt(t, mapAt(t, cfg, "jobs"), "release"), "steps")
		var script string
		for _, raw := range steps {
			step := asMap(t, raw, "release step")
			if step["name"] == "Isolate npm CLI package from GitHub draft" {
				script = stringAt(t, step, "run")
			}
		}
		if script == "" {
			t.Fatal("npm CLI isolation step script is missing")
		}

		const fullArtifactsJSON = `[
  {"name":"compozy_linux_x86_64.tar.gz","path":".release-dist/release/compozy_linux_x86_64.tar.gz","internal_type":1,"type":"Archive"},
  {"name":"checksums.txt","path":".release-dist/release/checksums.txt","internal_type":12,"type":"Checksum"},
  {"name":"checksums.txt.sigstore.json","path":".release-dist/release/checksums.txt.sigstore.json","internal_type":13,"type":"Signature"},
  {"name":"@compozy/cli","path":".release-dist/release/npm/@compozy/cli","internal_type":46,"type":"NPM Package"}
]`
		const githubOnlyArtifactsJSON = `[
  {"name":"compozy_linux_x86_64.tar.gz","path":".release-dist/release/compozy_linux_x86_64.tar.gz","internal_type":1,"type":"Archive"},
  {"name":"checksums.txt","path":".release-dist/release/checksums.txt","internal_type":12,"type":"Checksum"}
]`
		const npmOnlyArtifactsJSON = `[
  {"name":"@compozy/cli","path":".release-dist/release/npm/@compozy/cli","internal_type":46,"type":"NPM Package"}
]`

		cases := []struct {
			name               string
			cliState           string
			stageRelease       string
			writeNPMDir        bool
			writePackageJSON   bool
			artifactsJSON      string
			wantErr            bool
			wantExitCode       int
			wantNPMKeptOnErr   bool
			wantEmptyArtifacts bool
			wantStagedCLI      bool
			wantArtifactsLen   int
		}{
			{
				name:             "Should stage npm CLI and strip npm metadata from GitHub draft artifacts",
				cliState:         "missing",
				stageRelease:     "true",
				writeNPMDir:      true,
				writePackageJSON: true,
				artifactsJSON:    fullArtifactsJSON,
				wantStagedCLI:    true,
				wantArtifactsLen: 3,
			},
			{
				name:             "Should stage npm CLI during package-only recovery without requiring GitHub staging",
				cliState:         "missing",
				stageRelease:     "false",
				writeNPMDir:      true,
				writePackageJSON: true,
				artifactsJSON:    fullArtifactsJSON,
				wantStagedCLI:    true,
			},
			{
				name:             "Should keep GitHub artifacts intact when CLI is already published",
				cliState:         "published",
				stageRelease:     "true",
				artifactsJSON:    githubOnlyArtifactsJSON,
				wantArtifactsLen: 2,
			},
			{
				name:             "Should fail closed when CLI package manifest is missing",
				cliState:         "missing",
				stageRelease:     "true",
				writeNPMDir:      true,
				artifactsJSON:    fullArtifactsJSON,
				wantErr:          true,
				wantExitCode:     1,
				wantNPMKeptOnErr: true,
			},
			{
				name:               "Should fail closed when stripping npm leaves no GitHub artifacts",
				cliState:           "missing",
				stageRelease:       "true",
				writeNPMDir:        true,
				writePackageJSON:   true,
				artifactsJSON:      npmOnlyArtifactsJSON,
				wantErr:            true,
				wantExitCode:       1,
				wantEmptyArtifacts: true,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				repo := t.TempDir()
				releaseDist := filepath.Join(repo, ".release-dist", "release")
				if err := os.MkdirAll(releaseDist, 0o755); err != nil {
					t.Fatalf("create release dist dir: %v", err)
				}
				if tc.writeNPMDir {
					npmDir := filepath.Join(releaseDist, "npm", "@compozy", "cli")
					if err := os.MkdirAll(npmDir, 0o755); err != nil {
						t.Fatalf("create npm dir: %v", err)
					}
					if tc.writePackageJSON {
						if err := os.WriteFile(
							filepath.Join(npmDir, "package.json"),
							[]byte(`{"name":"@compozy/cli","version":"0.8.8"}`+"\n"),
							0o600,
						); err != nil {
							t.Fatalf("write npm package.json: %v", err)
						}
					}
				}
				artifactsPath := filepath.Join(releaseDist, "artifacts.json")
				if err := os.WriteFile(artifactsPath, []byte(tc.artifactsJSON), 0o600); err != nil {
					t.Fatalf("write artifacts.json: %v", err)
				}

				cmd := exec.CommandContext(t.Context(), "bash", "-c", script)
				cmd.Dir = repo
				cmd.Env = append(
					os.Environ(),
					"CLI_STATE="+tc.cliState,
					"STAGE_RELEASE="+tc.stageRelease,
					"RUNNER_TEMP="+t.TempDir(),
				)
				output, err := cmd.CombinedOutput()
				if (err != nil) != tc.wantErr {
					t.Fatalf("isolation script error = %v, wantErr %t; output: %s", err, tc.wantErr, output)
				}
				if tc.wantErr {
					exitErr, ok := errors.AsType[*exec.ExitError](err)
					if !ok || exitErr.ExitCode() != tc.wantExitCode {
						t.Fatalf("isolation script error = %T (%v), want *exec.ExitError code %d; output: %s",
							err, err, tc.wantExitCode, output)
					}
					_, npmStatErr := os.Stat(filepath.Join(releaseDist, "npm"))
					if tc.wantNPMKeptOnErr && npmStatErr != nil {
						t.Fatalf("expected script to abort before removing release/npm: %v", npmStatErr)
					}
					if tc.wantEmptyArtifacts {
						if !os.IsNotExist(npmStatErr) {
							t.Fatalf("expected release/npm removed before empty-artifacts guard: %v", npmStatErr)
						}
						filtered, readErr := os.ReadFile(artifactsPath)
						if readErr != nil || strings.TrimSpace(string(filtered)) != "[]" {
							t.Fatalf("filtered artifacts = %q (err=%v), want empty JSON array", filtered, readErr)
						}
					}
					return
				}

				if _, statErr := os.Stat(filepath.Join(releaseDist, "npm")); !os.IsNotExist(statErr) {
					t.Fatalf(".release-dist/release/npm still exists after isolation: %v", statErr)
				}
				stagedPkg := filepath.Join(repo, ".release-dist", "npm", "@compozy", "cli", "package.json")
				_, stagedErr := os.Stat(stagedPkg)
				if tc.wantStagedCLI && stagedErr != nil {
					t.Fatalf("staged CLI package.json missing: %v", stagedErr)
				}
				if !tc.wantStagedCLI && !os.IsNotExist(stagedErr) {
					t.Fatalf("unexpected staged CLI package.json: %v", stagedErr)
				}
				if tc.stageRelease == "true" {
					filtered, readErr := os.ReadFile(artifactsPath)
					if readErr != nil {
						t.Fatalf("read filtered artifacts.json: %v", readErr)
					}
					assertNotContainsText(t, "filtered GitHub draft artifacts", string(filtered), "NPM Package")
					assertNotContainsText(t, "filtered GitHub draft artifacts", string(filtered), "@compozy/cli")
					if got := strings.Count(string(filtered), `"internal_type"`); got != tc.wantArtifactsLen {
						t.Fatalf("filtered artifacts count = %d, want %d; json: %s", got, tc.wantArtifactsLen, filtered)
					}
				}
			})
		}
	})

	t.Run("Should skip release flake census when no release test job ran", func(t *testing.T) {
		t.Parallel()

		flakeCensus := workflowJobSection(t, workflow, "flake-census", "")
		for _, required := range []string{
			"always() && !cancel" + "led()",
			"needs.dry-run.result != 'skipped'",
			"needs.release-plan.result != 'skipped'",
			"needs.e2e-nightly.result != 'skipped'",
			"needs.e2e-desktop-nightly.result != 'skipped'",
			"needs.integration.result != 'skipped'",
		} {
			assertContainsText(t, "release flake-census guard", flakeCensus, required)
		}
	})
}

func TestDesktopReleaseSupportScripts(t *testing.T) {
	t.Parallel()

	root := findRepoRootForReleaseConfigTest(t)

	const wrongRequirement = "The signed app does not have the Apple team bridge requirement."
	for _, tc := range []struct {
		name, designated string
		satisfies        bool
		signer           string
		wantError        string
	}{
		{"Should accept the exact bridge requirement on a matching app", "bridge", true, "B652LX5VLB", ""},
		{"Should reject a single-team requirement", "old", true, "B652LX5VLB", wrongRequirement},
		{"Should reject an extra alternative after the bridge requirement", "bridge or true", true, "B652LX5VLB", wrongRequirement},
		{
			"Should reject an app that fails its own requirement",
			"bridge", false, "B652LX5VLB", "fixture: code failed to satisfy",
		},
		{
			"Should reject a bridge that another team signed",
			"bridge", true, "2TRP2P2Q2A", "fixture: the signer is 2TRP2P2Q2A",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bin := t.TempDir()
			// The signing job runs the real Apple tools. These fixtures exercise the shell failure paths.
			for name, script := range map[string]string{
				"csreq": "#!/bin/bash\necho 'designated => bridge'\n",
				"codesign": `#!/bin/bash
if [[ "$1" == "-d" ]]; then
  echo "Executable=fixture" >&2
  echo "designated => ${DR}"
elif [[ " $* " == *" -R=bridge "* ]]; then
  if [[ "${SATISFIES}" != true ]]; then
    echo "fixture: code failed to satisfy the requirement" >&2
    exit 3
  fi
elif [[ " $* " == *" -R=certificate leaf[subject.OU] = "* && " $* " != *"\"${SIGNER}\""* ]]; then
  echo "fixture: the signer is ${SIGNER}" >&2
  exit 3
fi
`,
			} {
				if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.CommandContext(t.Context(), "bash", "desktop/scripts/verify-mac-bridge.sh", "CompozyOS.app")
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"DR="+tc.designated, "SATISFIES="+strconv.FormatBool(tc.satisfies), "SIGNER="+tc.signer)
			output, err := cmd.CombinedOutput()
			if (err != nil) != (tc.wantError != "") || !strings.Contains(string(output), tc.wantError) {
				t.Fatalf("bridge check: %v, output %s, want error %q", err, output, tc.wantError)
			}
		})
	}

	t.Run("Should restore the AppImage executable bit after artifact transfer", func(t *testing.T) {
		t.Parallel()

		artifact := filepath.Join(t.TempDir(), "CompozyOS.AppImage")
		if err := os.WriteFile(artifact, []byte("fixture"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(AppImage) error = %v", err)
		}
		cmd := exec.CommandContext(
			t.Context(),
			"bash",
			filepath.Join(root, "scripts", "prepare-desktop-smoke-artifact.sh"),
			"linux",
			artifact,
		)
		cmd.Dir = root
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("prepare AppImage error = %v, output = %s", err, output)
		}
		info, err := os.Stat(artifact)
		if err != nil {
			t.Fatalf("os.Stat(AppImage) error = %v", err)
		}
		if info.Mode().Perm()&0o100 == 0 {
			t.Fatalf("AppImage mode = %o, want owner executable", info.Mode().Perm())
		}
	})

	t.Run("Should verify daemon identity across RFC3339Nano fractional precisions", func(t *testing.T) {
		t.Parallel()

		pid := strconv.Itoa(os.Getpid())
		ps := exec.CommandContext(t.Context(), "ps", "-p", pid, "-o", "lstart=")
		output, err := ps.CombinedOutput()
		if err != nil {
			t.Fatalf("ps process start error = %v, output = %s", err, output)
		}
		observed, err := time.ParseInLocation(
			"Mon Jan _2 15:04:05 2006",
			strings.TrimSpace(string(output)),
			time.Local,
		)
		if err != nil {
			t.Fatalf("time.ParseInLocation(process start) error = %v", err)
		}
		tests := []struct {
			name         string
			offset       time.Duration
			wantMismatch bool
		}{
			{name: "Should accept a whole second"},
			{name: "Should accept one fractional digit", offset: 200 * time.Millisecond},
			{name: "Should accept two fractional digits", offset: 210 * time.Millisecond},
			{name: "Should accept three fractional digits", offset: 213 * time.Millisecond},
			{name: "Should accept four fractional digits", offset: 213_400 * time.Microsecond},
			{name: "Should accept five fractional digits", offset: 213_450 * time.Microsecond},
			{name: "Should accept six fractional digits", offset: 213_456 * time.Microsecond},
			{name: "Should accept seven fractional digits", offset: 987_654_300 * time.Nanosecond},
			{name: "Should accept eight fractional digits", offset: 987_654_320 * time.Nanosecond},
			{name: "Should accept nine fractional digits", offset: 987_654_321 * time.Nanosecond},
			{
				name:         "Should reject a different process start time",
				offset:       10*time.Second + 987_654_321*time.Nanosecond,
				wantMismatch: true,
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				start := observed.Add(tc.offset).UTC().Format(time.RFC3339Nano)
				cmd := exec.CommandContext(
					t.Context(), "python3", filepath.Join(root, "scripts", "verify-process-start.py"), pid, start,
				)
				cmd.Dir = root
				output, err := cmd.CombinedOutput()
				if tc.wantMismatch {
					if err == nil {
						t.Fatalf("mismatched process identity unexpectedly passed: %s", output)
					}
					assertContainsText(
						t,
						"mismatched process identity",
						string(output),
						"recorded start time does not match",
					)
					return
				}
				if err != nil {
					t.Fatalf("process identity with start %s: %v, output = %s", start, err, output)
				}
			})
		}
	})
}
func TestReleasePreflightValidatesPublishWorkspace(t *testing.T) {
	t.Parallel()

	root := findRepoRootForReleaseConfigTest(t)
	preflight := filepath.Join(root, "scripts", "release-preflight.sh")
	tests := []struct {
		name            string
		contamination   string
		wantSuccess     bool
		wantOutputParts []string
	}{
		{
			name:        "Should accept a valid clean release workspace",
			wantSuccess: true,
			wantOutputParts: []string{
				"release preflight: PASS",
			},
		},
		{
			name:          "Should reject an untracked file in the release workspace",
			contamination: "untracked",
			wantOutputParts: []string{
				"Release worktree must be clean before publication",
				"?? release-workflow-tools/",
			},
		},
		{
			name:          "Should reject a tracked modification in the release workspace",
			contamination: "tracked",
			wantOutputParts: []string{
				"Release worktree must be clean before publication",
				" M RELEASE_BODY.md",
			},
		},
	}
	fixtureRepo, _ := newReleasePreflightFixture(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			repo := t.TempDir()
			if err := os.CopyFS(repo, os.DirFS(fixtureRepo)); err != nil {
				t.Fatalf("copy release preflight fixture: %v", err)
			}
			pathDir := filepath.Join(repo, "test-bin")
			switch tt.contamination {
			case "untracked":
				contamination := filepath.Join(repo, "release-workflow-tools", "tool.sh")
				if err := os.MkdirAll(filepath.Dir(contamination), 0o755); err != nil {
					t.Fatalf("os.MkdirAll(contamination) error = %v", err)
				}
				if err := os.WriteFile(contamination, []byte("#!/bin/sh\n"), 0o600); err != nil {
					t.Fatalf("os.WriteFile(contamination) error = %v", err)
				}
			case "tracked":
				releaseBody := filepath.Join(repo, "RELEASE_BODY.md")
				if err := os.WriteFile(releaseBody, []byte("# Changed release body\n"), 0o600); err != nil {
					t.Fatalf("os.WriteFile(RELEASE_BODY.md) error = %v", err)
				}
			}

			cmd := exec.CommandContext(t.Context(), "bash", preflight)
			cmd.Dir = repo
			cmd.Env = append(os.Environ(), "PATH="+pathDir+string(os.PathListSeparator)+os.Getenv("PATH"))
			output, err := cmd.CombinedOutput()
			if tt.wantSuccess && err != nil {
				t.Fatalf("release-preflight.sh error = %v, output = %s", err, output)
			}
			if !tt.wantSuccess && err == nil {
				t.Fatalf("release-preflight.sh unexpectedly succeeded, output = %s", output)
			}
			for _, want := range tt.wantOutputParts {
				assertContainsText(t, "release preflight output", string(output), want)
			}
		})
	}
}

func TestReleaseCloudRelayContract(t *testing.T) {
	t.Parallel()
	root := findRepoRootForReleaseConfigTest(t)
	script := filepath.Join(root, "scripts", "release-cloud-relay.sh")
	const required = "4178b45a83ea4748c93ec3a12499a9c8da292f91"
	const newer = "f40c5ab8d309bf34278246f8f6ad30d427731bba"
	const first = "200:cloud-0:" + required + ".123.1"
	const second = "200:cloud-1:" + newer + ".456.2"
	const healthy = `{"status":"ok"}`

	for _, tc := range []struct {
		name, next, body, wantError string
	}{
		{"Should accept both replicas with the required commit or a descendant", second, healthy, ""},
		{"Should reject an older replica", "200:cloud-1:" + strings.Repeat("a", 40), healthy, "cloud-1 at revision"},
		{"Should fail closed on a missing revision", "200:cloud-1:", healthy, "X-Compozy-Cloud-Revision"},
		{"Should reject a malformed deployment suffix", second + ".bad", healthy, "X-Compozy-Cloud-Revision"},
		{"Should require both replicas", first, healthy, "Only cloud-0"},
		{"Should reject an unhealthy replica", "503:cloud-1:" + newer, healthy, "not ready"},
		{"Should reject an empty health response", second, "", "not ready"},
		{"Should reject conflicting health responses", second, `{"status":"down"}` + healthy, "not ready"},
		{"Should stop when production is unreachable", "", healthy, "did not respond"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			curlStub := `#!/usr/bin/env bash
set -eu
[[ "${!#}" == https://cloud.compozy.com/healthz ]]
while [[ "$1" != --output ]]; do shift; done
if [[ ! -f requested ]]; then
  touch requested
  echo '{"status":"ok"}' >"$2"
  echo "$FIRST"
else
  [[ -n "$NEXT" ]]
  printf '%s' "$BODY" >"$2"
  echo "$NEXT"
fi
`
			gitStub := `#!/usr/bin/env bash
set -eu
[[ "$1 $2 $3" == "merge-base --is-ancestor $REQUIRED" ]]
[[ "$4" == "$REQUIRED" || "$4" == "$NEWER" ]]
`
			for name, contents := range map[string]string{"curl": curlStub, "git": gitStub} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.CommandContext(t.Context(), "bash", script)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"FIRST="+first, "NEXT="+tc.next, "BODY="+tc.body, "REQUIRED="+required, "NEWER="+newer)
			out, err := cmd.CombinedOutput()
			if (err != nil) != (tc.wantError != "") {
				t.Fatalf("relay check: %v, output: %s", err, out)
			}
			if tc.wantError != "" {
				for _, want := range []string{tc.wantError, required, "expires_at"} {
					assertContainsText(t, "relay check", string(out), want)
				}
			}
		})
	}
}

func TestReleasePublicationStateKeepsImmutableRegistryVersionsRecoverable(t *testing.T) {
	t.Parallel()

	root := findRepoRootForReleaseConfigTest(t)
	tests := []struct {
		name           string
		cliState       string
		extensionState string
		clientSDKState string
		reactSDKState  string
		releases       string
		wantState      string
		wantStage      string
		wantDesktop    string
		generation     string
		wantError      string
	}{
		{
			name:           "Should repair a missing GitHub release without rebuilding desktop",
			cliState:       "published",
			extensionState: "published",
			clientSDKState: "published",
			releases:       `[]`,
			wantState:      "missing_published_published_published",
			wantStage:      "true",
			wantDesktop:    "false",
		},
		{
			name:           "Should refuse an orphan React SDK release",
			cliState:       "published",
			extensionState: "missing",
			clientSDKState: "missing",
			reactSDKState:  "published",
			releases:       `[]`,
			wantError:      "@compozy/extension-react is published while @compozy/extension-sdk is missing",
		},
		{
			name:     "Should reject app SDK publication without its CLI release",
			cliState: "missing", extensionState: "missing", clientSDKState: "published", releases: `[]`,
			wantError: "@compozy/client is published while @compozy/cli is missing",
		},
		{
			name:           "Should require desktop validation for a fresh release",
			cliState:       "missing",
			extensionState: "missing",
			clientSDKState: "missing",
			releases:       `[]`,
			wantState:      "missing_missing_missing_missing",
			wantStage:      "true",
			wantDesktop:    "true",
		},
		{
			name:           "Should resume an orphaned draft without presenting its old desktop as fixed",
			cliState:       "published",
			extensionState: "published",
			clientSDKState: "published",
			releases: `[{"id":42,"tag_name":"v0.3.0-beta.15","target_commitish":"release-commit",` +
				`"draft":true,"assets":[{"id":1,"name":"checksums.txt","state":"uploaded","size":100},` +
				`{"id":2,"name":"checksums.txt.sigstore.json","state":"uploaded","size":1},` +
				`{"id":3,"name":"install.sh","state":"uploaded","size":1},` +
				`{"id":4,"name":"compozy_darwin_arm64.tar.gz","state":"uploaded","size":1}]}]`,
			wantState:   "draft_published_published_published",
			wantStage:   "false",
			wantDesktop: "false",
		},
		{
			name:           "Should repair a stale channel before npm publication",
			generation:     "0.3.0-beta.9",
			cliState:       "missing",
			extensionState: "missing",
			clientSDKState: "missing",
			releases: `[{"id":42,"tag_name":"v0.3.0-beta.15","target_commitish":"release-commit",` +
				`"draft":false,"assets":[{"id":1,"name":"checksums.txt","state":"uploaded","size":100},` +
				`{"id":2,"name":"checksums.txt.sigstore.json","state":"uploaded","size":1},` +
				`{"id":3,"name":"install.sh","state":"uploaded","size":1},` +
				`{"id":4,"name":"compozy_darwin_arm64.tar.gz","state":"uploaded","size":1}]}]`,
			wantState:   "published_missing_missing_missing",
			wantStage:   "false",
			wantDesktop: "true",
		},
		{
			name:     "Should keep an identical channel",
			cliState: "missing", extensionState: "missing", clientSDKState: "missing", releases: `[]`,
			generation: "0.3.0-beta.15",
			wantState:  "missing_missing_missing_missing", wantStage: "true", wantDesktop: "false",
		},
		{
			name:     "Should not move a newer stable channel backwards",
			cliState: "missing", extensionState: "missing", clientSDKState: "missing", releases: `[]`,
			generation: "0.3.0",
			wantState:  "missing_missing_missing_missing", wantStage: "true", wantDesktop: "false",
		},
		{
			name:     "Should reject an unreadable channel",
			cliState: "missing", extensionState: "missing", clientSDKState: "missing", releases: `[]`,
			generation: "not-a-version", wantError: "Invalid desktop generation",
		},
		{
			name:           "Should recover app SDK publication after the other packages succeeded",
			cliState:       "published",
			extensionState: "published",
			clientSDKState: "missing",
			releases:       `[]`,
			wantState:      "missing_published_published_missing",
			wantStage:      "true",
			wantDesktop:    "false",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			binDir := t.TempDir()
			npmStub := `#!/usr/bin/env bash
set -euo pipefail
if [[ "$1" != "view" ]]; then
  echo "unexpected authenticated npm command: $*" >&2
  exit 1
fi
package="$2"
state="${CLI_STATE}"
if [[ "${package}" == @compozy/extension-sdk@* ]]; then state="${EXTENSION_STATE}"; fi
if [[ "${package}" == @compozy/client@* ]]; then state="${CLIENT_SDK_STATE}"; fi
if [[ "${package}" == @compozy/extension-react@* ]]; then state="${REACT_SDK_STATE}"; fi
if [[ "${state}" == "published" ]]; then printf '%s\n' "${RELEASE_VERSION}"; exit 0; fi
echo 'npm error E404 404 Not Found' >&2
exit 1
`
			ghStub := `#!/usr/bin/env bash
set -euo pipefail
if [[ "$*" == *"releases/assets/2" ]]; then
  printf 'bundle'
  exit 0
fi
if [[ "$*" == *"releases/assets/1" ]]; then
  printf '%064d  compozy_darwin_arm64.tar.gz\n' 0
  exit 0
fi
printf '[%s]\n' "${GH_RELEASES}"
`
			curlStub := `#!/usr/bin/env bash
set -euo pipefail
[[ "$*" == *"generation.json?ref=channel-beta"* ]]
if [[ -z "$GENERATION" ]]; then printf 404; exit 0; fi
while [[ "$1" != --output ]]; do shift; done
printf '{"version":"%s"}\n' "$GENERATION" >"$2"
printf 200
`
			for name, contents := range map[string]string{"npm": npmStub, "gh": ghStub, "curl": curlStub} {
				if err := os.WriteFile(filepath.Join(binDir, name), []byte(contents), 0o755); err != nil {
					t.Fatalf("os.WriteFile(%s stub) error = %v", name, err)
				}
			}

			outputPath := filepath.Join(t.TempDir(), "github-output")
			cmd := exec.CommandContext(
				t.Context(),
				"bash",
				filepath.Join(root, "scripts", "release-publication-state.sh"),
			)
			cmd.Dir = root
			baseEnv := slices.DeleteFunc(os.Environ(), func(entry string) bool {
				return strings.HasPrefix(entry, "NPM_TOKEN=") || strings.HasPrefix(entry, "NODE_AUTH_TOKEN=")
			})
			baseEnv = append(baseEnv,
				"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"CLI_STATE="+tt.cliState,
				"EXTENSION_STATE="+tt.extensionState,
				"CLIENT_SDK_STATE="+tt.clientSDKState,
				"REACT_SDK_STATE="+tt.reactSDKState,
				"GH_RELEASES="+tt.releases,
				"GH_TOKEN=fixture",
				"RELEASE_CHANNEL=beta",
				"GENERATION="+tt.generation,
				"GITHUB_OUTPUT="+outputPath,
				"GITHUB_REPOSITORY=compozy/compozy",
				"RELEASE_COMMIT=release-commit",
				"RELEASE_TAG=v0.3.0-beta.15",
				"RELEASE_VERSION=0.3.0-beta.15",
				"RUNNER_TEMP="+t.TempDir(),
			)
			cmd.Env = baseEnv
			output, err := cmd.CombinedOutput()
			if tt.wantError != "" {
				if err == nil {
					t.Fatalf("invalid publication state succeeded: %s", output)
				}
				assertContainsText(t, "publication state failure", string(output), tt.wantError)
				return
			}
			if err != nil {
				t.Fatalf("release-publication-state.sh error = %v, output = %s", err, output)
			}
			decision, err := os.ReadFile(outputPath)
			if err != nil {
				t.Fatalf("os.ReadFile(GITHUB_OUTPUT) error = %v", err)
			}
			assertContainsText(t, "publication state", string(decision), "publication_state="+tt.wantState)
			assertContainsText(t, "React SDK publication state", string(decision), "react_sdk_state=missing")
			assertContainsText(t, "app SDK publication state", string(decision), "client_sdk_state="+tt.clientSDKState)
			assertContainsText(t, "stage decision", string(decision), "stage_release="+tt.wantStage)
			assertContainsText(t, "desktop decision", string(decision), "desktop_required="+tt.wantDesktop)
			if tt.wantStage == "false" && tt.cliState == "missing" {
				_, rest, ok := strings.Cut(string(decision), "recovery_checksums=")
				if !ok {
					t.Fatal("CLI recovery requires the release checksums")
				}
				path, _, _ := strings.Cut(rest, "\n")
				bundle, err := os.ReadFile(path + ".sigstore.json")
				if err != nil || string(bundle) != "bundle" {
					t.Fatalf("unexpected checksum signature bundle: %s, error = %v", bundle, err)
				}
			} else {
				assertNotContainsText(t, "non-recovery path", string(decision), "recovery_checksums=")
			}
		})
	}
}

func TestReleaseWorkflowKeepsRepositoryCleanBeforeTagPublication(t *testing.T) {
	t.Parallel()

	root := findRepoRootForReleaseConfigTest(t)
	workflow := readTextFile(t, root, filepath.Join(".github", "workflows", "release.yml"))

	t.Run("Should share workflow tool staging outside the release checkout", func(t *testing.T) {
		t.Parallel()

		for _, snippet := range []string{
			"&load-release-workflow-tools",
			"*load-release-workflow-tools",
			"GH_TOKEN: ${{ github.token }}\n          WORKFLOW_COMMIT: ${{ github.sha }}",
			"release-publication-state.sh",
			"release-cloud-relay.sh",
			"release-preflight.sh",
			"verify-process-start.py",
			"Accept: application/vnd.github.raw+json",
			"repos/${GITHUB_REPOSITORY}/contents/scripts/${workflow_tool}?ref=${WORKFLOW_COMMIT}",
			`*.sh) bash -n "${target}" ;;`,
			`*.py) python3 -m py_compile "${target}" ;;`,
			"Unsupported release workflow tool",
			`run: bash "${RUNNER_TEMP}/release-publication-state.sh"`,
		} {
			assertContainsText(t, "release workflow", workflow, snippet)
		}
		if got := strings.Count(workflow, "Accept: application/vnd.github.raw+json"); got != 2 {
			t.Fatalf("release workflow raw loader count = %d, want scripts and GoReleaser config", got)
		}
		assertNotContainsText(t, "release workflow", workflow, ".release-workflow-tools")
	})

	t.Run("Should check the production relay before publishing tags even during recovery", func(t *testing.T) {
		t.Parallel()
		jobs := mapAt(t, parseYAMLMap(t, []byte(workflow), "release.yml"), "jobs")
		steps := sliceAt(t, mapAt(t, jobs, "release"), "steps")
		checked := false
		for _, raw := range steps {
			step := asMap(t, raw, "release step")
			run, _ := step["run"].(string)
			if strings.TrimSpace(run) == `bash "${RUNNER_TEMP}/release-cloud-relay.sh"` {
				if _, conditional := step["if"]; conditional {
					t.Fatal("the relay check must also run during release recovery")
				}
				if value, exists := step["continue-on-error"]; exists && value != false {
					t.Fatal("a failed relay check must stop publication")
				}
				checked = true
			}
			if strings.Contains(run, "git push --atomic origin") {
				if !checked {
					t.Fatal("the production relay check must precede the tag push")
				}
				return
			}
		}
		t.Fatal("the release job has no atomic tag push")
	})

	t.Run("Should run the same preflight before dry-run and tag publication", func(t *testing.T) {
		t.Parallel()
		releasePRTrigger := "startsWith(github.event.pull_request.title, 'build: release ')"
		if got := strings.Count(workflow, releasePRTrigger); got != 6 {
			t.Fatalf("semantic release PR trigger count = %d, want 6", got)
		}
		assertContainsText(
			t,
			"semantic release merge trigger",
			workflow,
			"startsWith(github.event.head_commit.message, 'build: release ')",
		)
		assertContainsText(
			t,
			"semantic prepared release merge trigger",
			workflow,
			"startsWith(github.event.head_commit.message, 'build: prepare release ')",
		)
		assertNotContainsText(t, "non-conventional release title", workflow, "release: release ")

		preflightDefinition := strings.Index(workflow, "- &run-release-preflight")
		if preflightDefinition == -1 {
			t.Fatal("release workflow missing shared preflight definition")
		}
		dryRun := strings.Index(workflow, `go run "${{ env.PR_RELEASE_MODULE }}" dry-run --ci-output`)
		if dryRun == -1 {
			t.Fatal("release workflow missing release PR dry-run")
		}
		if preflightDefinition > dryRun {
			t.Fatal("release workflow must run the preflight before the release PR dry-run")
		}

		preflightAlias := strings.Index(workflow, "- *run-release-preflight")
		if preflightAlias == -1 {
			t.Fatal("release workflow missing production preflight alias")
		}
		tagPush := strings.Index(workflow, `git push --atomic origin "refs/tags/${RELEASE_TAG}"`)
		if tagPush == -1 {
			t.Fatal("release workflow missing release tag push")
		}
		prepare := strings.Index(workflow, "name: Prepare release artifacts without publication")
		publish := strings.Index(workflow, "name: Stage GitHub draft without publishing npm")
		if prepare < 0 || prepare >= tagPush || publish <= tagPush {
			t.Fatal("publish both tags after artifact preparation and before the GitHub draft")
		}
		if preflightAlias > tagPush {
			t.Fatal("release workflow must run the preflight before pushing the release tag")
		}
		if got := strings.Count(workflow, `run: bash "${RUNNER_TEMP}/release-preflight.sh"`); got != 1 {
			t.Fatalf("release workflow preflight definition count = %d, want 1 shared definition", got)
		}
		assertNotContainsText(t, "release workflow", workflow, "git status --porcelain --untracked-files=normal")
	})
}

func TestThirdPartyActionsUseImmutableRevisions(t *testing.T) {
	t.Parallel()
	root := findRepoRootForReleaseConfigTest(t)
	commit := regexp.MustCompile(`^[a-f0-9]{40}$`)
	var inspect func(string, any)
	inspect = func(path string, node any) {
		switch value := node.(type) {
		case map[string]any:
			for key, child := range value {
				if key == "uses" {
					ref, ok := child.(string)
					if !ok {
						t.Errorf("%s: invalid uses value %v", path, child)
						continue
					}
					if strings.HasPrefix(ref, "./") || strings.HasPrefix(ref, "actions/") {
						continue
					}
					if _, rev, ok := strings.Cut(ref, "@"); !ok || !commit.MatchString(rev) {
						t.Errorf("%s: pin %s to a full commit SHA", path, ref)
					}
				} else {
					inspect(path, child)
				}
			}
		case []any:
			for _, child := range value {
				inspect(path, child)
			}
		}
	}
	for _, pattern := range []string{"workflows/*.y*ml", "actions/*/action.y*ml"} {
		files, err := filepath.Glob(filepath.Join(root, ".github", pattern))
		if err != nil || len(files) == 0 {
			t.Fatalf("glob %s: %v, found %d", pattern, err, len(files))
		}
		for _, path := range files {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			inspect(path, parseYAMLMap(t, data, path))
		}
	}
}

func TestReleaseWorkflowVerifiesGoReleaserWithCompatibleCosign(t *testing.T) {
	t.Parallel()
	const goReleaser = "goreleaser/goreleaser-action@a4f02ab5355a589de60d917a659ce617ed19b3de"

	root := findRepoRootForReleaseConfigTest(t)
	workflow := readTextFile(t, root, filepath.Join(".github", "workflows", "release.yml"))
	setupAction := readTextFile(t, root, filepath.Join(".github", "actions", "setup-release", "action.yml"))

	t.Run("Should pin Cosign v3 in dry-run and production", func(t *testing.T) {
		t.Parallel()

		assertContainsText(t, "release workflow", workflow, `COSIGN_VERSION: "v3.1.3"`)
		if got := strings.Count(workflow, "cosign-version: ${{ env.COSIGN_VERSION }}"); got != 2 {
			t.Fatalf("release workflow Cosign input count = %d, want 2", got)
		}
		assertNotContainsText(t, "release workflow", workflow, "COSIGN_EXPERIMENTAL")
	})

	t.Run("Should install Cosign before GoReleaser verification", func(t *testing.T) {
		t.Parallel()

		cosignInputStart := strings.Index(setupAction, "  cosign-version:\n")
		cosignInputEnd := strings.Index(setupAction, "  setup-docker:\n")
		if cosignInputStart == -1 || cosignInputEnd == -1 || cosignInputStart >= cosignInputEnd {
			t.Fatal("setup release action missing Cosign input block")
		}
		cosignInput := setupAction[cosignInputStart:cosignInputEnd]
		assertContainsText(t, "setup release Cosign input", cosignInput, "required: true")
		assertNotContainsText(t, "setup release Cosign input", cosignInput, "default:")
		assertContainsText(t, "setup release action", setupAction,
			"uses: sigstore/cosign-installer@6f9f17788090df1f26f669e9d70d6ae9567deba6")

		cosignSetup := strings.Index(setupAction, "- name: Setup Cosign for artifact signing")
		goReleaserSetup := strings.Index(setupAction, "- name: Setup GoReleaser")
		if cosignSetup == -1 || goReleaserSetup == -1 {
			t.Fatal("setup release action missing Cosign or GoReleaser setup step")
		}
		if cosignSetup > goReleaserSetup {
			t.Fatal("setup release action must install Cosign before GoReleaser verification")
		}
		assertContainsText(t, "setup release action", setupAction, "uses: "+goReleaser)
	})

	t.Run("Should expose the pinned verifier to the production release action", func(t *testing.T) {
		t.Parallel()

		productionSetup := strings.LastIndex(workflow, "- name: Setup Release Tools")
		if productionSetup == -1 {
			t.Fatal("release workflow missing production setup")
		}
		productionSection := workflow[productionSetup:]
		productionPrerequisites, _, found := strings.Cut(
			productionSection,
			"- uses: "+goReleaser,
		)
		if !found {
			t.Fatal("release workflow missing production GoReleaser action")
		}
		assertContainsText(
			t,
			"production release prerequisites",
			productionPrerequisites,
			"cosign-version: ${{ env.COSIGN_VERSION }}",
		)
		for _, name := range []string{
			"Prepare release artifacts without publication",
			"Isolate npm CLI package from GitHub draft",
			"Stage GitHub draft without publishing npm",
		} {
			assertContainsText(t, "production GoReleaser actions", productionSection, "name: "+name)
		}
		if got := strings.Count(productionSection, "- uses: "+goReleaser); got != 2 {
			t.Fatalf("production GoReleaser action count = %d, want one prepare and one publish", got)
		}
	})
}

func TestSDKPublisher(t *testing.T) {
	t.Parallel()

	t.Run("Should accept prerelease and build metadata together", func(t *testing.T) {
		t.Parallel()

		root := findRepoRootForReleaseConfigTest(t)
		cmd := exec.CommandContext(
			t.Context(),
			"bash",
			filepath.Join(root, "scripts", "publish-sdk-package.sh"),
			"sdk/client",
			"1.2.3-rc.1+build.7",
			"INVALID",
		)
		output, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatal("publish-sdk-package.sh error = nil, want invalid npm tag rejection")
		}
		if !strings.Contains(string(output), "npm tag is invalid") {
			t.Fatalf("publish-sdk-package.sh output = %s, want npm tag validation", output)
		}
	})

	for _, packageName := range []string{"@compozy/extension-sdk", "@compozy/client", "@compozy/extension-react"} {
		t.Run("Should stage the release version and provenance for "+packageName, func(t *testing.T) {
			t.Parallel()
			cmd, source, published, argsPath := newSDKPublisherFixture(t, packageName, "missing", false)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("SDK publisher = %v, output: %s", err, output)
			}
			manifest := readYAMLMap(t, published, "package.json")
			assertEqualString(t, "published name", stringAt(t, manifest, "name"), packageName)
			assertEqualString(t, "published version", stringAt(t, manifest, "version"), "0.4.0-beta.7")
			if packageName == "@compozy/extension-react" {
				deps := mapAt(t, manifest, "dependencies")
				assertEqualString(
					t,
					"published SDK dependency",
					stringAt(t, deps, "@compozy/extension-sdk"),
					"0.4.0-beta.7",
				)
			}
			original := readYAMLMap(t, source, "package.json")
			assertEqualString(t, "source version", stringAt(t, original, "version"), "0.0.0")
			assertEqualString(
				t,
				"published README",
				readTextFile(t, published, "README.md"),
				"SDK package documentation\n",
			)
			publishArgs := readTextFile(t, filepath.Dir(argsPath), filepath.Base(argsPath))
			for _, want := range []string{"--access\npublic\n", "--tag\nbeta\n", "--provenance\n"} {
				assertContainsText(t, "npm publish arguments", publishArgs, want)
			}
			assertNotContainsText(t, "live publish arguments", publishArgs, "--dry-run")
			if packageName == "@compozy/client" {
				versionCheck := exec.CommandContext(t.Context(), "node", "--input-type=module", "-e", `
import { createRequire } from "node:module";
import { pathToFileURL } from "node:url";
const require = createRequire(import.meta.url);
console.log(require(process.argv[1]).CLIENT_VERSION);
console.log((await import(pathToFileURL(process.argv[2]))).CLIENT_VERSION);
`, filepath.Join(published, "dist", "cjs", "version.js"), filepath.Join(published, "dist", "esm", "version.js"))
				versions, err := versionCheck.CombinedOutput()
				if err != nil || string(versions) != "0.4.0-beta.7\n0.4.0-beta.7\n" {
					t.Fatalf("published runtime versions = %q, err = %v", versions, err)
				}
				assertContainsText(
					t,
					"published declaration",
					readTextFile(t, published, "dist/types/version.d.ts"),
					`"0.4.0-beta.7"`,
				)
				assertContainsText(
					t,
					"source runtime version",
					readTextFile(t, source, "src/version.ts"),
					`"0.0.0-dev"`,
				)
			}
		})
	}

	t.Run("Should use dry-run publication for an unpublished app package", func(t *testing.T) {
		t.Parallel()
		cmd, _, _, argsPath := newSDKPublisherFixture(t, "@compozy/client", "registry-error", true)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("SDK publisher dry run = %v, output: %s", err, output)
		}
		assertContainsText(
			t,
			"npm dry run arguments",
			readTextFile(t, filepath.Dir(argsPath), filepath.Base(argsPath)),
			"--dry-run\n",
		)
	})

	for _, testCase := range []struct {
		name       string
		state      string
		wantError  bool
		wantOutput string
	}{
		{name: "Should skip an immutable version that was already published", state: "published", wantOutput: "already published"},
		{name: "Should stop on registry uncertainty before building or publishing", state: "registry-error", wantError: true,
			wantOutput: "could not determine whether @compozy/client@0.4.0-beta.7 is published"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			cmd, source, _, argsPath := newSDKPublisherFixture(t, "@compozy/client", testCase.state, false)
			output, err := cmd.CombinedOutput()
			if (err != nil) != testCase.wantError {
				t.Fatalf("SDK publisher = %v, want error %t; output: %s", err, testCase.wantError, output)
			}
			assertContainsText(t, "publisher result", string(output), testCase.wantOutput)
			for _, marker := range []string{argsPath, filepath.Join(source, "build-called")} {
				if _, err := os.Stat(marker); !os.IsNotExist(err) {
					t.Fatalf("unexpected build/publication marker %s: %v", marker, err)
				}
			}
		})
	}

	t.Run("Should stop publication when a runtime version artifact is missing", func(t *testing.T) {
		t.Parallel()
		cmd, source, _, argsPath := newSDKPublisherFixture(t, "@compozy/client", "missing", false)
		if err := os.Remove(filepath.Join(source, "dist", "cjs", "version.js")); err != nil {
			t.Fatalf("remove fixture artifact: %v", err)
		}
		if output, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("SDK publisher unexpectedly accepted incomplete runtime: %s", output)
		}
		if _, err := os.Stat(argsPath); !os.IsNotExist(err) {
			t.Fatalf("incomplete runtime reached npm publish: %v", err)
		}
	})
}

func newSDKPublisherFixture(
	t *testing.T,
	packageName, registryState string,
	dryRun bool,
) (*exec.Cmd, string, string, string) {
	t.Helper()
	root := findRepoRootForReleaseConfigTest(t)
	fixture := t.TempDir()
	source := filepath.Join(fixture, "sdk")
	published := filepath.Join(fixture, "published")
	bin := filepath.Join(fixture, "bin")
	argsPath := filepath.Join(fixture, "publish-args")
	files := map[string]string{
		"sdk/package.json": fmt.Sprintf(
			`{"name":%q,"private":false,"version":"0.0.0","license":"MIT"}`,
			packageName,
		),
		"sdk/LICENSE":           "MIT\n",
		"sdk/README.md":         "SDK package documentation\n",
		"sdk/dist/cjs/index.js": "module.exports = {};\n",
		"bin/bun":               "#!/bin/sh\nexit 0\n",
		"bin/bunx": `#!/usr/bin/env bash
set -euo pipefail
[[ "$*" == "turbo run build --filter=${FAKE_PACKAGE_NAME}" ]]
printf 'built\n' >"${FAKE_SOURCE}/build-called"
`,
		"bin/npm": `#!/usr/bin/env bash
set -euo pipefail
case "$1" in
  view)
    [[ "$2" == "${FAKE_PACKAGE_NAME}@0.4.0-beta.7" ]]
    case "${FAKE_REGISTRY_STATE}" in
      published) printf '0.4.0-beta.7\n' ;;
      missing) echo 'npm error E404 404 Not Found' >&2; exit 1 ;;
      *) echo 'npm error E503 service unavailable' >&2; exit 1 ;;
    esac
    ;;
  publish)
    mkdir -p "${FAKE_PUBLISHED}"
    cp -R "$2/." "${FAKE_PUBLISHED}/"
    printf '%s\n' "$@" >"${FAKE_PUBLISH_ARGS}"
    ;;
  *) echo 'unexpected npm invocation' >&2; exit 2 ;;
esac
`,
	}
	if packageName == "@compozy/extension-react" {
		files["sdk/package.json"] = `{"name":"@compozy/extension-react","private":false,"version":"0.0.0","license":"MIT","dependencies":{"@compozy/extension-sdk":"workspace:*"}}`
	}
	if packageName == "@compozy/client" {
		files["sdk/src/version.ts"] = "export const CLIENT_VERSION = \"0.0.0-dev\";\n"
		files["sdk/dist/esm/package.json"] = `{"type":"module"}`
		files["sdk/dist/esm/version.js"] = files["sdk/src/version.ts"]
		files["sdk/dist/cjs/version.js"] = "exports.CLIENT_VERSION = \"0.0.0-dev\";\n"
		files["sdk/dist/types/version.d.ts"] = "export declare const CLIENT_VERSION = \"0.0.0-dev\";\n"
	}
	for name, contents := range files {
		file := filepath.Join(fixture, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatalf("create publisher fixture directory: %v", err)
		}
		if err := os.WriteFile(file, []byte(contents), 0o755); err != nil {
			t.Fatalf("write publisher fixture: %v", err)
		}
	}
	args := []string{filepath.Join(root, "scripts", "publish-sdk-package.sh")}
	if dryRun {
		args = append(args, "--dry-run")
	}
	args = append(args, source, "0.4.0-beta.7", "beta")
	cmd := exec.CommandContext(t.Context(), "bash", args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"FAKE_PACKAGE_NAME="+packageName, "FAKE_REGISTRY_STATE="+registryState, "FAKE_SOURCE="+source,
		"FAKE_PUBLISHED="+published, "FAKE_PUBLISH_ARGS="+argsPath)
	return cmd, source, published, argsPath
}

func TestNPMReleasePolicyWaitsForRegistryReadiness(t *testing.T) {
	t.Parallel()

	t.Run("Should wait until every package dist-tag converges", func(t *testing.T) {
		t.Parallel()

		root := findRepoRootForReleaseConfigTest(t)
		binDir := t.TempDir()
		counterPath := filepath.Join(binDir, "extension-sdk-queries")
		clientCounterPath := filepath.Join(binDir, "client-sdk-queries")
		npmStub := `#!/usr/bin/env bash
set -euo pipefail
if [[ "${1:-}" != "view" || "${3:-}" != "dist-tags" ]]; then
  printf 'unexpected npm invocation: %s\n' "$*" >&2
  exit 64
fi
if [[ "${2:-}" == "@compozy/extension-sdk" || "${2:-}" == "@compozy/client" ]]; then
  counter="${FAKE_NPM_SDK_COUNTER}"
  stale_attempts=1
  if [[ "$2" == "@compozy/client" ]]; then
    counter="${FAKE_NPM_CLIENT_COUNTER}"
    stale_attempts=2
  fi
  query_count=0
  if [[ -f "${counter}" ]]; then
    query_count="$(<"${counter}")"
  fi
  query_count=$((query_count + 1))
  printf '%s\n' "${query_count}" >"${counter}"
  if ((query_count <= stale_attempts)); then
    printf '{"latest":"0.3.0-beta.3","beta":"0.3.0-beta.5"}\n'
    exit 0
  fi
fi
printf '{"latest":"0.2.15","beta":"0.3.0-beta.6"}\n'
`
		if err := os.WriteFile(filepath.Join(binDir, "npm"), []byte(npmStub), 0o755); err != nil {
			t.Fatalf("os.WriteFile(npm stub) error = %v", err)
		}
		if err := os.WriteFile(filepath.Join(binDir, "sleep"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatalf("os.WriteFile(sleep stub) error = %v", err)
		}

		cmd := exec.CommandContext(
			t.Context(),
			"bash",
			filepath.Join(root, "scripts", "release-npm-readiness.sh"),
			"0.3.0-beta.6",
			"beta",
			"@compozy/cli",
			"@compozy/extension-sdk",
			"@compozy/extension-react",
			"@compozy/client",
		)
		cmd.Env = append(
			os.Environ(),
			"FAKE_NPM_SDK_COUNTER="+counterPath,
			"FAKE_NPM_CLIENT_COUNTER="+clientCounterPath,
			"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
		)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("release-npm-readiness.sh error = %v, output = %s", err, output)
		}
		if !strings.Contains(string(output), "npm release policy converged after 3 attempts") {
			t.Fatalf("release-npm-readiness.sh output = %s, want convergence evidence", output)
		}
		for _, path := range []string{counterPath, clientCounterPath} {
			counter, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read SDK query counter: %v", err)
			}
			if got, want := string(counter), "3\n"; got != want {
				t.Fatalf("SDK query count = %q, want %q", got, want)
			}
		}
	})

	t.Run("Should reject a beta release that moves the latest tag without retrying", func(t *testing.T) {
		t.Parallel()

		root := findRepoRootForReleaseConfigTest(t)
		binDir := t.TempDir()
		sleepMarker := filepath.Join(binDir, "sleep-called")
		npmStub := `#!/bin/sh
set -eu
printf '{"latest":"0.3.0-beta.6","beta":"0.3.0-beta.6"}\n'
`
		if err := os.WriteFile(filepath.Join(binDir, "npm"), []byte(npmStub), 0o755); err != nil {
			t.Fatalf("os.WriteFile(npm stub) error = %v", err)
		}
		sleepStub := "#!/bin/sh\nset -eu\nprintf 'called\\n' >\"${FAKE_SLEEP_MARKER}\"\n"
		if err := os.WriteFile(filepath.Join(binDir, "sleep"), []byte(sleepStub), 0o755); err != nil {
			t.Fatalf("os.WriteFile(sleep stub) error = %v", err)
		}

		cmd := exec.CommandContext(
			t.Context(),
			"bash",
			filepath.Join(root, "scripts", "release-npm-readiness.sh"),
			"0.3.0-beta.6",
			"beta",
			"@compozy/extension-sdk",
		)
		cmd.Env = append(
			os.Environ(),
			"FAKE_SLEEP_MARKER="+sleepMarker,
			"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
		)
		output, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("release-npm-readiness.sh error = nil, output = %s", output)
		}
		if !strings.Contains(string(output), "latest moved during a beta release") {
			t.Fatalf("release-npm-readiness.sh output = %s, want latest-tag policy failure", output)
		}
		sleepCalls, readErr := os.ReadFile(sleepMarker)
		if readErr == nil {
			t.Fatalf("release-npm-readiness.sh retried a terminal policy violation: %s", sleepCalls)
		}
		if !os.IsNotExist(readErr) {
			t.Fatalf("os.ReadFile(sleep marker) error = %v", readErr)
		}
	})

	t.Run("Should stop with the last observed tags when readiness times out", func(t *testing.T) {
		t.Parallel()

		root := findRepoRootForReleaseConfigTest(t)
		binDir := t.TempDir()
		npmStub := `#!/bin/sh
set -eu
printf '{"latest":"0.3.0-beta.3","beta":"0.3.0-beta.5"}\n'
`
		if err := os.WriteFile(filepath.Join(binDir, "npm"), []byte(npmStub), 0o755); err != nil {
			t.Fatalf("os.WriteFile(npm stub) error = %v", err)
		}

		cmd := exec.CommandContext(
			t.Context(),
			"bash",
			filepath.Join(root, "scripts", "release-npm-readiness.sh"),
			"0.3.0-beta.6",
			"beta",
			"@compozy/extension-sdk",
		)
		cmd.Env = append(
			os.Environ(),
			"NPM_RELEASE_READINESS_TIMEOUT_SECONDS=1",
			"NPM_RELEASE_READINESS_INTERVAL_SECONDS=1",
			"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
		)
		output, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("release-npm-readiness.sh error = nil, output = %s", output)
		}
		for _, want := range []string{
			"npm release policy did not converge within 1s",
			"@compozy/extension-sdk beta points to 0.3.0-beta.5, want 0.3.0-beta.6",
		} {
			if !strings.Contains(string(output), want) {
				t.Fatalf("release-npm-readiness.sh output = %s, want %q", output, want)
			}
		}
	})
}

func TestChangelogConfigPreservesCompozyOSHardCut(t *testing.T) {
	t.Parallel()

	root := findRepoRootForReleaseConfigTest(t)
	cliffConfig := readTextFile(t, root, "cliff.toml")
	firstMessageParser := strings.Index(cliffConfig, `{ message = "^feat"`)
	if firstMessageParser == -1 {
		t.Fatal(`cliff.toml missing the first conventional commit parser`)
	}

	legacyCommits := []struct {
		name string
		sha  string
	}{
		{
			name: "Should exclude the leaked test daemon fix from CompozyOS releases",
			sha:  "00dba6a1c32bc4a032b177961919578b62d62b1f",
		},
		{
			name: "Should exclude the legacy task archive fix from CompozyOS releases",
			sha:  "c202311c8430fc0d4a7442e2dc715cabfbdc68a1",
		},
		{
			name: "Should exclude the inherited runtime model fix from CompozyOS releases",
			sha:  "f2f2cf8c2f4b526f726878fcbb732de5ce955ee9",
		},
	}
	for _, legacyCommit := range legacyCommits {
		t.Run(legacyCommit.name, func(t *testing.T) {
			t.Parallel()

			parser := `{ sha = "` + legacyCommit.sha + `", skip = true }`
			parserIndex := strings.Index(cliffConfig, parser)
			if parserIndex == -1 {
				t.Fatalf("cliff.toml missing hard-cut parser %q", parser)
			}
			if parserIndex > firstMessageParser {
				t.Fatalf("hard-cut parser %q must precede conventional message parsers", parser)
			}
		})
	}

	t.Run("Should exclude internal commit types from every release surface", func(t *testing.T) {
		t.Parallel()

		for _, commitType := range []string{"docs", "build", "ci"} {
			parser := `{ message = "^` + commitType + `(?:\\([^)]*\\))?!?:", skip = true }`
			parserIndex := strings.Index(cliffConfig, parser)
			if parserIndex == -1 {
				t.Fatalf("cliff.toml missing internal commit parser %q", parser)
			}
			if parserIndex > firstMessageParser {
				t.Fatalf("internal commit parser %q must precede conventional message parsers", parser)
			}
		}
		assertContainsText(t, "cliff.toml", cliffConfig, "protect_breaking_commits = false")
	})

	t.Run("Should retain the CompozyOS migration commit", func(t *testing.T) {
		t.Parallel()

		migrationParser := `{ sha = "8eeb8a3813fcc268c7a0d241e5e3f8c7b8c6c1b6", skip = true }`
		assertNotContainsText(t, "cliff.toml", cliffConfig, migrationParser)
	})
}

func findRepoRootForReleaseConfigTest(t *testing.T) string {
	t.Helper()

	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd() error = %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".goreleaser.yml")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("repo root with .goreleaser.yml not found")
		}
		dir = parent
	}
}

func newReleasePreflightFixture(t *testing.T) (string, string) {
	t.Helper()

	repo := t.TempDir()
	root := findRepoRootForReleaseConfigTest(t)
	installTemplate := "#!/bin/sh\n" +
		"VERSION=\"${COMPOZY_VERSION:-__COMPOZY_PINNED_VERSION__}\"\n" +
		"COSIGN_VERSION=\"v3.1.3\"\n" +
		"# checksums.txt.sigstore.json\n" +
		"# refs/heads/main\n"
	goreleaserConfig := "before:\n" +
		"  hooks:\n" +
		"    - bash scripts/render-install-script.sh {{ .Tag }} .artifacts/install.sh\n" +
		"release:\n" +
		"  extra_files:\n" +
		"    - glob: ./.artifacts/install.sh\n" +
		"signs:\n" +
		"  - args:\n" +
		"      - \"--bundle=${signature}\"\n" +
		"npms:\n" +
		"  - name: \"@compozy/cli\"\n"
	files := map[string]string{
		"RELEASE_BODY.md":                    "# Release body\n",
		"RELEASE_NOTES.md":                   "# Release notes\n",
		".goreleaser.release-header.md.tmpl": "# Header\n",
		".goreleaser.release-footer.md.tmpl": "# Footer\n",
		"scripts/install.template.sh":        installTemplate,
		// The preflight executes the real renderer against the fixture template.
		"scripts/render-install-script.sh": readTextFile(t, root, filepath.Join("scripts", "render-install-script.sh")),
		".goreleaser.yml":                  goreleaserConfig,
	}
	for path, contents := range files {
		target := filepath.Join(repo, path)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatalf("os.MkdirAll(%s) error = %v", path, err)
		}
		if err := os.WriteFile(target, []byte(contents), 0o600); err != nil {
			t.Fatalf("os.WriteFile(%s) error = %v", path, err)
		}
	}

	pathDir := filepath.Join(repo, "test-bin")
	if err := os.MkdirAll(pathDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(test-bin) error = %v", err)
	}
	goStub := "#!/bin/sh\nset -eu\n" +
		`[ "$*" = "run github.com/magefile/mage@v1.17.2 releaseInstallCheck" ]` + "\n"
	if err := os.WriteFile(filepath.Join(pathDir, "go"), []byte(goStub), 0o755); err != nil {
		t.Fatalf("os.WriteFile(go stub) error = %v", err)
	}

	runReleasePreflightFixtureCommand(t, repo, "git", "init", "--initial-branch=main")
	runReleasePreflightFixtureCommand(t, repo, "git", "config", "user.name", "Compozy Release Preflight")
	runReleasePreflightFixtureCommand(t, repo, "git", "config", "user.email", "release-preflight@compozy.com")
	runReleasePreflightFixtureCommand(t, repo, "git", "add", ".")
	runReleasePreflightFixtureCommand(
		t,
		repo,
		"git",
		"commit",
		"-m",
		"test: seed release preflight",
	)
	return repo, pathDir
}

func runReleasePreflightFixtureCommand(t *testing.T, dir string, name string, args ...string) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir = dir
	cmd.Env = append(
		os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_SYSTEM="+os.DevNull,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %s error = %v, output = %s", name, strings.Join(args, " "), err, output)
	}
}

func readTextFile(t *testing.T, root string, rel string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("os.ReadFile(%s) error = %v", rel, err)
	}
	return string(data)
}

func readYAMLMap(t *testing.T, root string, rel string) map[string]any {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("os.ReadFile(%s) error = %v", rel, err)
	}
	return parseYAMLMap(t, data, rel)
}

func parseYAMLMap(t *testing.T, data []byte, label string) map[string]any {
	t.Helper()

	var cfg map[string]any
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("yaml.Unmarshal(%s) error = %v", label, err)
	}
	return cfg
}

func workflowJobSection(t *testing.T, workflow string, job string, nextJob string) string {
	t.Helper()

	startMarker := "\n  " + job + ":\n"
	start := strings.Index(workflow, startMarker)
	if start == -1 {
		t.Fatalf("release workflow job %q missing", job)
	}
	start++
	if nextJob == "" {
		return workflow[start:]
	}

	endMarker := "\n  " + nextJob + ":\n"
	endOffset := strings.Index(workflow[start:], endMarker)
	if endOffset == -1 {
		t.Fatalf("release workflow job %q missing after %q", nextJob, job)
	}
	return workflow[start : start+endOffset]
}

func mapAt(t *testing.T, src map[string]any, key string) map[string]any {
	t.Helper()

	value, ok := src[key]
	if !ok {
		t.Fatalf("%s missing", key)
	}
	return asMap(t, value, key)
}

func asMap(t *testing.T, value any, label string) map[string]any {
	t.Helper()

	item, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("%s type = %T, want map[string]any", label, value)
	}
	return item
}

func sliceAt(t *testing.T, src map[string]any, key string) []any {
	t.Helper()

	value, ok := src[key]
	if !ok {
		t.Fatalf("%s missing", key)
	}
	items, ok := value.([]any)
	if !ok {
		t.Fatalf("%s type = %T, want []any", key, value)
	}
	return items
}

func stringAt(t *testing.T, src map[string]any, key string) string {
	t.Helper()

	value, ok := src[key]
	if !ok {
		t.Fatalf("%s missing", key)
	}
	text, ok := value.(string)
	if !ok {
		t.Fatalf("%s type = %T, want string", key, value)
	}
	return text
}

func intAt(t *testing.T, src map[string]any, key string) int {
	t.Helper()

	value, ok := src[key]
	if !ok {
		t.Fatalf("%s missing", key)
	}
	number, ok := value.(int)
	if !ok {
		t.Fatalf("%s type = %T, want int", key, value)
	}
	return number
}

func assertEqualInt(t *testing.T, label string, got int, want int) {
	t.Helper()

	if got != want {
		t.Fatalf("%s = %d, want %d", label, got, want)
	}
}

func stringSliceContains(values []any, want string) bool {
	for _, value := range values {
		if text, ok := value.(string); ok && text == want {
			return true
		}
	}
	return false
}

func stringsFromSlice(t *testing.T, values []any, label string) []string {
	t.Helper()

	items := make([]string, 0, len(values))
	for index, value := range values {
		text, ok := value.(string)
		if !ok {
			t.Fatalf("%s[%d] type = %T, want string", label, index, value)
		}
		items = append(items, text)
	}
	return items
}

func stringListContains(values []string, want string) bool {
	return slices.Contains(values, want)
}

func firstMapAt(t *testing.T, src map[string]any, key string) map[string]any {
	t.Helper()

	items := sliceAt(t, src, key)
	if len(items) == 0 {
		t.Fatalf("%s is empty", key)
	}
	return asMap(t, items[0], key+"[0]")
}

func shellAssignment(t *testing.T, script string, key string) string {
	t.Helper()

	prefix := key + "=\""
	for line := range strings.SplitSeq(script, "\n") {
		if value, ok := strings.CutPrefix(line, prefix); ok {
			trimmed, ok := strings.CutSuffix(value, "\"")
			if !ok {
				t.Fatalf("%s assignment = %q, want quoted shell string", key, line)
			}
			return trimmed
		}
	}
	t.Fatalf("install.sh missing %s assignment", key)
	return ""
}

func assertEqualString(t *testing.T, label string, got string, want string) {
	t.Helper()

	if got != want {
		t.Fatalf("%s = %q, want %q", label, got, want)
	}
}

func assertContainsText(t *testing.T, label string, text string, want string) {
	t.Helper()

	if !strings.Contains(text, want) {
		t.Fatalf("%s missing %q", label, want)
	}
}

func assertNotContainsText(t *testing.T, label string, text string, unwanted string) {
	t.Helper()

	if strings.Contains(text, unwanted) {
		t.Fatalf("%s contains %q", label, unwanted)
	}
}

func assertUniqueSBOMIDs(t *testing.T, sboms []any) {
	t.Helper()

	seen := make(map[string]struct{}, len(sboms))
	for index, entry := range sboms {
		sbom := asMap(t, entry, "sboms[]")
		id := stringAt(t, sbom, "id")
		if _, ok := seen[id]; ok {
			t.Fatalf("sboms[%d].id = %q, want unique SBOM IDs", index, id)
		}
		seen[id] = struct{}{}
	}
}

func assertSBOMArtifact(t *testing.T, sboms []any, id string, artifact string) {
	t.Helper()

	for _, entry := range sboms {
		sbom := asMap(t, entry, "sboms[]")
		if stringAt(t, sbom, "id") == id && stringAt(t, sbom, "artifacts") == artifact {
			return
		}
	}
	t.Fatalf("sboms = %#v, want id %q with artifacts %q", sboms, id, artifact)
}

func assertReleaseExtraFile(t *testing.T, extraFiles []any, glob string, nameTemplate string) {
	t.Helper()

	for _, entry := range extraFiles {
		extraFile := asMap(t, entry, "release.extra_files[]")
		if stringAt(t, extraFile, "glob") != glob {
			continue
		}
		if nameTemplate == "" {
			if _, hasNameTemplate := extraFile["name_template"]; !hasNameTemplate {
				return
			}
			continue
		}
		if stringAt(t, extraFile, "name_template") == nameTemplate {
			return
		}
	}
	t.Fatalf("release.extra_files = %#v, want glob %q with name_template %q", extraFiles, glob, nameTemplate)
}

func assertExtraFileGlob(t *testing.T, label string, extraFiles []any, glob string) {
	t.Helper()

	for _, entry := range extraFiles {
		extraFile := asMap(t, entry, label+"[]")
		if stringAt(t, extraFile, "glob") == glob {
			return
		}
	}
	t.Fatalf("%s = %#v, want glob %q", label, extraFiles, glob)
}
