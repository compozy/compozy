package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnosticcontract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/spf13/cobra"
)

const (
	extensionWithDependenciesFlagName   = "with-dependencies"
	extensionAllowUnverifiedDepFlagName = "allow-unverified-dependency"
	extensionForceFlagName              = "force"
	// Dependency states consent cannot satisfy (rule 12). Experimental.
	extensionDependencyStateMissing            = "missing"
	extensionDependencyStateDisabled           = "disabled"
	extensionDependencyStateVersionUnmet       = "version_unmet"
	extensionDependencyStateInstalledElsewhere = "installed_elsewhere"
)

var errExtensionDependenciesDeclined = errors.New("cli: dependency install declined; nothing was installed")

type extensionDependencyFlags struct {
	withDependencies bool
	allowUnverified  []string
}

func (f *extensionDependencyFlags) register(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&f.withDependencies, extensionWithDependenciesFlagName, false,
		"Experimental. Install missing and enable disabled dependencies first, each through its own trust gate")
	cmd.Flags().StringArrayVar(&f.allowUnverified, extensionAllowUnverifiedDepFlagName, nil,
		"Experimental. Allow one unverified dependency by name (repeatable); --allow-unverified covers only "+
			"the requested extension")
}

func (f *extensionDependencyFlags) apply(plan extensionInstallPlan) error {
	consent := make(map[string]contract.ExtensionDependencyConsent)
	for _, raw := range f.allowUnverified {
		name := strings.TrimSpace(raw)
		if name == "" {
			return cliErrorf("cli: --%s requires a dependency name", extensionAllowUnverifiedDepFlagName)
		}
		item := consent[name]
		item.AllowUnverified = true
		consent[name] = item
	}
	for index := range plan.Attempts {
		plan.Attempts[index].WithDependencies = f.withDependencies
		if len(consent) > 0 {
			plan.Attempts[index].Dependencies = maps.Clone(consent)
		}
	}
	return nil
}

// confirmUnverified asks once before the dependencies named by --allow-unverified-dependency
// install unverified, like the requested extension's own --allow-unverified; structured output needs --yes.
func (f *extensionDependencyFlags) confirmUnverified(cmd *cobra.Command, yes bool) error {
	if len(f.allowUnverified) == 0 || yes {
		return nil
	}
	return promptExtensionUnverifiedConsent(cmd, "--"+extensionAllowUnverifiedDepFlagName, fmt.Sprintf(
		humanLabel("Dependency checksums of %s are unverified. Continue with allow_unverified for them? [y/N] "),
		strings.Join(f.allowUnverified, ", ")))
}

// pinExtensionDependencyDigests pins each acquired dependency to the digest the preview reviewed, like the
// requested extension's own expected_digest. Explicit consent stays untouched otherwise.
func pinExtensionDependencyDigests(
	ctx context.Context, deps commandDeps, plan extensionInstallPlan, preview *ExtensionInstallPreviewRecord,
) error {
	if preview == nil {
		client, err := requireExtensionDaemonClient(ctx, deps)
		if err != nil {
			return err
		}
		reviewed, err := runExtensionInstallAttempts(
			plan.Attempts,
			func(request InstallExtensionRequest) (ExtensionInstallPreviewRecord, error) {
				return client.PreviewExtensionInstall(ctx, request)
			},
		)
		if err != nil {
			return err
		}
		preview = &reviewed
	}
	dependencies := preview.Dependencies
	for index := range plan.Attempts {
		request := &plan.Attempts[index]
		for _, dependency := range dependencies {
			if dependency.DigestSHA256 == "" {
				continue
			}
			if request.Dependencies == nil {
				request.Dependencies = make(map[string]contract.ExtensionDependencyConsent)
			}
			item := request.Dependencies[dependency.Name]
			item.ExpectedDigest = cmp.Or(item.ExpectedDigest, dependency.DigestSHA256)
			request.Dependencies[dependency.Name] = item
		}
	}
	return nil
}

// promptExtensionInstallDependencies answers extension_dependencies_required on an interactive terminal: one
// consolidated preview, one consent, then each artifact's own trust gate in order. It reports false when the
// refusal is not prompted (no TTY, a node consent cannot install, or another error), so the caller keeps the error.
func promptExtensionInstallDependencies(
	cmd *cobra.Command, deps commandDeps, prompter *extensionInputPrompter, plan extensionInstallPlan, installErr error,
) (extensionInstallPlan, bool, error) {
	apiErr, ok := errors.AsType[*extensionOperationAPIError](installErr)
	if !ok || apiErr.payload.Code != diagnosticcontract.CodeExtensionDependenciesRequired ||
		apiErr.payload.Dependency != "" ||
		len(apiErr.payload.Dependencies) == 0 ||
		slices.ContainsFunc(apiErr.payload.Dependencies, extensionDependencyBlocked) {
		return plan, false, nil
	}
	interactive, err := extensionInputsInteractive(cmd, deps)
	if err != nil || !interactive {
		return plan, false, err
	}
	dependencies := apiErr.payload.Dependencies
	if err := writeExtensionDependencyPreview(cmd, dependencies); err != nil {
		return plan, false, err
	}
	if err := prompter.confirm(cmd.Context(), humanLabel("Install these dependencies first")); err != nil {
		return plan, false, err
	}
	retry := extensionInstallPlan{Attempts: slices.Clone(plan.Attempts)}
	consent := make(map[string]contract.ExtensionDependencyConsent, len(dependencies))
	for _, dependency := range dependencies {
		item, err := prompter.dependencyGates(
			cmd.Context(),
			dependency,
			retry.Attempts[0].Dependencies[dependency.Name],
		)
		if err != nil {
			return plan, false, err
		}
		consent[dependency.Name] = item
	}
	for index := range retry.Attempts {
		merged := maps.Clone(retry.Attempts[index].Dependencies)
		if merged == nil {
			merged = make(map[string]contract.ExtensionDependencyConsent, len(consent))
		}
		maps.Copy(merged, consent)
		retry.Attempts[index].Dependencies = merged
		retry.Attempts[index].WithDependencies = true
	}
	return retry, true, nil
}

// dependencyGates pins the reviewed artifact and prompts for its unverified checksum when required.
func (p *extensionInputPrompter) dependencyGates(
	ctx context.Context, dependency contract.ExtensionDependencyPayload, item contract.ExtensionDependencyConsent,
) (contract.ExtensionDependencyConsent, error) {
	item.ExpectedDigest = cmp.Or(item.ExpectedDigest, dependency.DigestSHA256)
	name := safeLoopPromptText(dependency.Name)
	if dependency.ConsentRequired && !item.AllowUnverified {
		if err := p.confirm(
			ctx,
			fmt.Sprintf(humanLabel("%s is not registry-verified. Install it anyway"), name),
		); err != nil {
			return item, err
		}
		item.AllowUnverified = true
	}
	return item, nil
}

// confirm asks one y/N question; anything but yes declines the whole dependency install.
func (p *extensionInputPrompter) confirm(ctx context.Context, question string) error {
	value, _, err := p.promptOne(ctx, extensionPromptInput{
		ID: question, Prompt: question, Type: extensionInputTypeBoolean, Required: true,
	})
	if err != nil {
		return err
	}
	if string(value) != toolBoolTrue {
		return errExtensionDependenciesDeclined
	}
	return nil
}

func writeExtensionDependencyPreview(cmd *cobra.Command, dependencies []contract.ExtensionDependencyPayload) error {
	var output strings.Builder
	output.WriteString(humanLabel("Dependencies (experimental):\n"))
	for _, dependency := range dependencies {
		trust := extensionDependencyTrustWord(dependency)
		version := cmp.Or(dependency.Version, dependency.InstalledVersion, "?")
		fmt.Fprintf(
			&output,
			humanLabel("  • %s %s from %s %s — %s, %s"),
			safeLoopPromptText(dependency.Name),
			safeLoopPromptText(
				version,
			),
			dependency.Source,
			safeLoopPromptText(dependency.Ref),
			humanLabel(dependency.State),
			trust,
		)
		fmt.Fprintf(
			&output,
			humanLabel(", required by %s\n"),
			safeLoopPromptText(strings.Join(dependency.RequiredBy, ", ")),
		)
	}
	if _, err := fmt.Fprint(cmd.ErrOrStderr(), output.String()); err != nil {
		return wrapCLIError("cli: write extension dependency preview", err)
	}
	return nil
}

// extensionDependencyErrorMessage renders the experimental dependency refusals with the next step. enabling selects
// the guidance of `extension enable`, which has no --with-dependencies flag.
func (format OutputFormat) extensionDependencyErrorMessage(
	payload contract.ExtensionOperationErrorPayload,
	enabling bool,
) (string, bool) {
	switch {
	case payload.Code == diagnosticcontract.CodeExtensionDependenciesRequired && payload.Dependency != "":
		return format.extensionErrorText(apiErrorMessage(payload.Error, "")), true
	case payload.Code == diagnosticcontract.CodeExtensionDependenciesRequired:
		items := make([]string, 0, len(payload.Dependencies))
		for _, dependency := range payload.Dependencies {
			items = append(items, dependency.Name+" ("+format.label(dependency.State)+")")
		}
		next := format.extensionDependencyNextStep(payload, enabling)
		return fmt.Sprintf(format.label("extension dependencies unmet: %s. %s (%s)"), strings.Join(items, ", "), next,
			payload.Code), true
	case payload.Code == diagnosticcontract.CodeExtensionDependencyInUse:
		items := make([]string, 0, len(payload.Dependents))
		for _, dependent := range payload.Dependents {
			items = append(items, fmt.Sprintf(format.label("%s (workspace %s, profile %s)"), dependent.Name,
				cmp.Or(dependent.WorkspaceID, "global"), cmp.Or(dependent.Profile, format.label("all"))))
		}
		return fmt.Sprintf(
			format.label("extension is still required by: %s. Pass --force to proceed (experimental). (%s)"),
			strings.Join(items, ", "),
			payload.Code,
		), true
	case payload.Dependency != "":
		return fmt.Sprintf(
			format.label("%s (dependency %s%s)"),
			format.extensionErrorText(apiErrorMessage(payload.Error, "")),
			payload.Dependency,
			format.extensionDependencyGateHint(payload),
		), true
	}
	return "", false
}

// extensionDependencyNextStep names what unblocks an extension_dependencies_required refusal. Consent cannot
// install a dependency whose source has no satisfying version or that would replace another cell's copy.
func (format OutputFormat) extensionDependencyNextStep(
	payload contract.ExtensionOperationErrorPayload,
	enabling bool,
) string {
	if payload.RetryCommand != "" {
		return format.label("Run first: ") + payload.RetryCommand
	}
	for _, dependency := range payload.Dependencies {
		if step := format.extensionDependencyBlockedStep(dependency); step != "" {
			return step
		}
	}
	if enabling {
		return format.extensionEnableDependencyNextStep(payload.Dependencies)
	}
	return format.label("Pass --with-dependencies to install them first (experimental).")
}

// extensionDependencyBlockedStep guides a blocked dependency the daemon names no working command for: neither
// `extension update` nor a reinstall from the dependency source reaches its min_version.
func (format OutputFormat) extensionDependencyBlockedStep(dependency contract.ExtensionDependencyPayload) string {
	minVersion := cmp.Or(dependency.MinVersion, format.label("the required version"))
	switch {
	case dependency.State == extensionDependencyStateInstalledElsewhere:
		return fmt.Sprintf(
			format.label("Another scope or profile uses a different copy of %s %s; reinstall it there from a "+
				"source that provides %s or later first."),
			dependency.Name,
			dependency.InstalledVersion,
			minVersion,
		)
	case dependency.State != extensionDependencyStateVersionUnmet:
		return ""
	case dependency.InstalledVersion == "":
		return fmt.Sprintf(format.label("The source of %s provides %s; no version satisfies min_version %s."),
			dependency.Name, cmp.Or(dependency.Version, format.label("no release")), minVersion)
	default:
		return fmt.Sprintf(format.label("No update of %s %s reaches min_version %s; reinstall it from a source that "+
			"provides it first."), dependency.Name, dependency.InstalledVersion, minVersion)
	}
}

// extensionEnableDependencyNextStep turns on disabled dependencies and installs missing ones; only install
// accepts --with-dependencies.
func (format OutputFormat) extensionEnableDependencyNextStep(
	dependencies []contract.ExtensionDependencyPayload,
) string {
	var steps, missing []string
	for _, dependency := range dependencies {
		switch dependency.State {
		case extensionDependencyStateDisabled:
			steps = append(steps, format.label("Enable first: compozy extension enable ")+dependency.Name+".")
		case extensionDependencyStateMissing:
			missing = append(missing, dependency.Name)
		}
	}
	if len(missing) > 0 {
		steps = append(steps, fmt.Sprintf(format.label("Install %s first, or reinstall this extension with "+
			"`compozy extension install <source> --with-dependencies` (experimental)."), strings.Join(missing, ", ")))
	}
	return strings.Join(steps, " ")
}

// extensionDependencyBlocked reports a dependency that --with-dependencies cannot install.
func extensionDependencyBlocked(dependency contract.ExtensionDependencyPayload) bool {
	return dependency.State == extensionDependencyStateVersionUnmet ||
		dependency.State == extensionDependencyStateInstalledElsewhere
}

func (format OutputFormat) extensionDependencyGateHint(payload contract.ExtensionOperationErrorPayload) string {
	if payload.Code == diagnosticcontract.CodeExtensionChecksumUnverified {
		return format.label("; pass --") + extensionAllowUnverifiedDepFlagName + " " + payload.Dependency
	}
	return ""
}

// extensionForceQuery adds force=true to a removal when the command carried --force.
func extensionForceQuery(ctx context.Context, query url.Values) url.Values {
	if !extensionpkg.DependencyForced(ctx) {
		return query
	}
	values := cloneQueryValues(query)
	values.Set(extensionForceFlagName, toolBoolTrue)
	return values
}

// withExtensionForce carries --force to the remove and enablement requests (rule 14).
func withExtensionForce(cmd *cobra.Command, force bool) {
	cmd.SetContext(extensionpkg.WithDependencyForce(cmd.Context(), force))
}

func registerExtensionForceFlag(cmd *cobra.Command, force *bool) {
	cmd.Flags().BoolVar(force, extensionForceFlagName, false,
		"Experimental. Proceed while an installed dependent still needs the extension; the dependent then "+
			"reports unmet_dependencies. Nothing cascades")
}

// extensionDependencyTrustWord names the recorded registry tier; only official and community are verified.
// Consent granted earlier is not verification, so an installed unverified package stays "unverified".
func extensionDependencyTrustWord(dependency contract.ExtensionDependencyPayload) string {
	tier := dependency.RegistryTier
	if !dependency.ConsentRequired && (tier == "official" || tier == "community") {
		return fmt.Sprintf(humanLabel("registry-verified (%s)"), humanLabel(tier))
	}
	return humanLabel("unverified")
}
