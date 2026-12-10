package extensionpkg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	apicontract "github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/extension/agentplugin"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
)

// IssueSeverity classifies one extension validation issue.
type IssueSeverity = extensioncontract.IssueSeverity

const (
	// IssueSeverityError blocks extension use.
	IssueSeverityError = extensioncontract.IssueSeverityError
	// IssueSeverityWarning reports non-blocking authoring guidance.
	IssueSeverityWarning = extensioncontract.IssueSeverityWarning
	// IssueSeverityWarn reports one non-blocking portable component skip.
	IssueSeverityWarn = extensioncontract.IssueSeverityWarn
)

// ValidationIssue is one positioned extension validation diagnostic.
type ValidationIssue = extensioncontract.ValidationIssue

// ValidationReport is the structured daemon-free result shared by CLI and native authoring surfaces.
type ValidationReport = apicontract.ExtensionValidatePayload

// ValidateBundle validates a built or resource-only extension archive without executing extension code.
func ValidateBundle(dir string) (*Manifest, []ValidationIssue, error) {
	manifest, err := LoadManifest(dir)
	if err != nil {
		issues, validationErr := validationIssuesForError(dir, err)
		return nil, issues, validationErr
	}
	if err := validateStaticKitResources(context.Background(), dir, manifest); err != nil {
		issues, validationErr := validationIssuesForError(dir, err)
		return nil, issues, validationErr
	}
	return manifest, commandAmbiguityWarnings(manifest, extensionManifestPath(dir)), nil
}

func validationIssuesForError(dir string, err error) ([]ValidationIssue, error) {
	issue, handled, issueErr := validationIssueForError(dir, err)
	if issueErr != nil {
		return nil, issueErr
	}
	if handled {
		return []ValidationIssue{issue}, nil
	}
	return nil, err
}

// ValidateBundleReport adds the permission-derived consent summary to ValidateBundle.
func ValidateBundleReport(dir string, pluginName ...string) (*ValidationReport, error) {
	return ValidateBundleReportWithAgentPluginDataDir(dir, "", pluginName...)
}

// ValidateBundleReportWithAgentPluginDataDir validates against instance-owned plugin data.
func ValidateBundleReportWithAgentPluginDataDir(dir, dataDir string, pluginName ...string) (*ValidationReport, error) {
	format, dualManifest, err := extensionValidationFormat(dir, pluginName...)
	if err != nil {
		if errors.Is(err, ErrAgentPluginManifestInvalid) {
			return invalidAgentPluginValidationReport(err), nil
		}
		return nil, err
	}
	if format == FormatAgentPlugin {
		return validateAgentPluginBundleReport(dir, dataDir, pluginName...)
	}

	manifest, issues, err := ValidateBundle(dir)
	if err != nil {
		return nil, err
	}
	report := &ValidationReport{
		Status: validationStatus(issues), Format: string(FormatCompozy),
		Issues: issues, DualManifest: dualManifest,
	}
	if manifest == nil {
		report.ConsentAreas = []ConsentArea{}
		return report, nil
	}
	components, err := DescribeTranscriptComponents(manifest, "")
	if err != nil {
		return nil, err
	}
	report.Manifest = &apicontract.ExtensionManifestSummary{
		TranscriptComponents: components,
		Name:                 manifest.Name,
		Version:              manifest.Version,
		Description:          manifest.Description,
		MinCompozyVersion:    manifest.MinCompozyVersion,
		Provides:             append([]string{}, manifest.Capabilities.Provides...),
		Permissions:          append([]string{}, manifest.Permissions.Requires...),
	}
	consent, err := DeriveConsentAreas(manifest.Permissions.Requires)
	if err != nil {
		return nil, fmt.Errorf("extension: derive validation consent areas: %w", err)
	}
	report.ConsentAreas = consent
	if report.ConsentAreas == nil {
		report.ConsentAreas = []ConsentArea{}
	}
	return report, nil
}

func extensionValidationFormat(dir string, pluginName ...string) (ExtensionFormat, bool, error) {
	root := strings.TrimSpace(dir)
	pluginPath := filepath.Join(root, agentPluginManifestFileName)
	pluginInfo, pluginErr := os.Lstat(pluginPath)
	pluginExists := pluginErr == nil
	if pluginErr != nil && !errors.Is(pluginErr, os.ErrNotExist) {
		return "", false, fmt.Errorf("extension: inspect Agent Plugins manifest %q: %w", pluginPath, pluginErr)
	}
	for _, name := range []string{manifestTOMLFileName, manifestJSONFileName} {
		if exists, err := fileExists(filepath.Join(root, name)); err != nil {
			return "", false, err
		} else if exists {
			return FormatCompozy, pluginExists, nil
		}
	}
	if pluginExists && !pluginInfo.Mode().IsRegular() {
		return "", false, agentPluginFormatDetectionError(root)
	}
	status, declared, err := agentplugin.ClassifyManifest(root)
	if err != nil {
		return "", false, err
	}
	if status == agentplugin.SchemaSupported {
		return FormatAgentPlugin, false, nil
	}
	if status == agentplugin.SchemaUnrelated && pluginExists && (declared == "" || len(pluginName) > 0) {
		document, readErr := agentplugin.ReadManifest(root)
		if readErr == nil && document.ValidJSON() {
			return FormatAgentPlugin, false, nil
		}
	}
	if pluginExists || status == agentplugin.SchemaUnsupportedVersion {
		return "", false, agentPluginFormatDetectionError(root)
	}
	for _, component := range []string{"skills", "mcp.json", ".mcp.json"} {
		if _, err := os.Lstat(filepath.Join(root, component)); err == nil {
			return FormatAgentPlugin, false, nil
		}
	}
	return FormatCompozy, false, nil
}

func agentPluginFormatDetectionError(root string) error {
	if _, err := LoadManifest(root); err != nil {
		return err
	}
	return fmt.Errorf("extension: Agent Plugins format detection failed for %q", root)
}

func validateAgentPluginBundleReport(dir, dataDir string, pluginName ...string) (*ValidationReport, error) {
	root, err := filepath.Abs(strings.TrimSpace(dir))
	if err != nil {
		return nil, err
	}
	opts := agentplugin.LoadOptions{}
	document, readErr := agentplugin.ReadManifest(root)
	_, missing := errors.AsType[*agentplugin.NotManifestError](readErr)
	if readErr != nil && !missing {
		return nil, readErr
	}
	clientRoot := false
	if readErr == nil {
		status, _ := document.Classify()
		clientRoot = document.Layout == agentplugin.LayoutStandard && status == agentplugin.SchemaUnrelated
	}
	if len(pluginName) > 0 {
		opts.Name = pluginName[0]
	} else if missing || clientRoot {
		opts.Name = filepath.Base(root)
	}
	if dataDir == "" {
		name := opts.Name
		if name == "" && readErr == nil {
			name, err = document.Name()
			if err != nil {
				return invalidAgentPluginValidationReport(err), nil
			}
		}
		dataDir, err = defaultAgentPluginDataDir(root, name)
		if err != nil {
			return nil, err
		}
	}
	opts.DataDir = dataDir
	pkg, err := agentplugin.Load(root, opts)
	if err != nil {
		if manifestErr, ok := errors.AsType[*agentplugin.ManifestError](err); ok {
			return invalidAgentPluginValidationReport(
				newAgentPluginManifestValidationError(filepath.Join(root, agentPluginManifestFileName), manifestErr),
			), nil
		}
		return nil, fmt.Errorf("extension: validate Agent Plugins package %q: %w", root, err)
	}
	manifest, err := SynthesizeAgentPluginManifest(pkg, root)
	if err != nil {
		return nil, err
	}
	if err := validateStaticKitResources(context.Background(), root, manifest); err != nil {
		issues, validationErr := validationIssuesForError(root, err)
		if validationErr != nil {
			return nil, validationErr
		}
		return &ValidationReport{
			Status: validationStatusInvalid, Format: string(FormatAgentPlugin), Name: pkg.Name, Version: pkg.Version,
			Issues: issues,
		}, nil
	}
	inputs := make([]apicontract.MarketplaceInputPayload, 0, len(manifest.Inputs))
	for _, input := range manifest.Inputs {
		inputs = append(inputs, apicontract.MarketplaceInputPayload{
			ID: input.ID, Prompt: input.Prompt, Type: input.Type, Required: input.Required, Default: input.Default,
			Binding: apicontract.MarketplaceInputBindingPayload{Type: input.Binding.Type, Name: input.Binding.Name},
		})
	}
	return &ValidationReport{
		Inputs:      inputs,
		Status:      "valid",
		Format:      string(FormatAgentPlugin),
		Name:        pkg.Name,
		Version:     pkg.Version,
		WouldIngest: agentPluginValidationComponents(root, pkg),
		Issues:      agentPluginValidationWarnings(pkg.Diagnostics),
	}, nil
}

func invalidAgentPluginValidationReport(err error) *ValidationReport {
	issues := []ValidationIssue{{
		Path: filepath.Base(agentPluginManifestFileName), Scope: agentPluginManifestFileName,
		Message: err.Error(), Severity: IssueSeverityError,
	}}
	if manifestErr, ok := errors.AsType[*AgentPluginManifestValidationError](err); ok &&
		manifestErr != nil && len(manifestErr.Issues) > 0 {
		issues = make([]ValidationIssue, 0, len(manifestErr.Issues))
		for _, issue := range manifestErr.Issues {
			issues = append(issues, ValidationIssue{
				Path: agentPluginManifestFileName, Scope: agentPluginManifestFileName,
				Field: strings.TrimSpace(issue.Path), Message: strings.TrimSpace(issue.Message),
				Severity: IssueSeverityError,
			})
		}
	}
	return &ValidationReport{Status: validationStatusInvalid, Format: string(FormatAgentPlugin), Issues: issues}
}

func agentPluginValidationComponents(root string, pkg *agentplugin.Package) []apicontract.ExtensionValidationComponent {
	components := make([]apicontract.ExtensionValidationComponent, 0, len(pkg.Skills)+len(pkg.Servers))
	for _, skill := range pkg.Skills {
		detail, err := filepath.Rel(root, skill.Dir)
		if err != nil {
			detail = filepath.Join("skills", skill.Name)
		}
		components = append(components, apicontract.ExtensionValidationComponent{
			Kind: agentPluginSkillKind, Name: skill.Name, Detail: filepath.ToSlash(detail),
		})
	}
	for _, server := range pkg.Servers {
		components = append(components, apicontract.ExtensionValidationComponent{
			Kind: agentPluginMCPServerKind, Name: server.Name, Transport: server.Transport, Detail: server.Transport,
		})
	}
	slices.SortStableFunc(components, func(left, right apicontract.ExtensionValidationComponent) int {
		if left.Kind != right.Kind {
			if left.Kind == agentPluginSkillKind {
				return -1
			}
			return 1
		}
		return strings.Compare(left.Name, right.Name)
	})
	return components
}

func agentPluginValidationWarnings(values []agentplugin.Diagnostic) []ValidationIssue {
	issues := make([]ValidationIssue, 0, len(values))
	for _, item := range values {
		severity := IssueSeverityWarn
		if item.Code == agentplugin.ClientMCPDiscovered {
			severity = apicontract.IssueSeverityInfo
		}
		issues = append(issues, ValidationIssue{
			Code:  item.Code,
			Scope: strings.TrimSpace(item.Scope), Message: strings.TrimSpace(item.Message), Severity: severity,
		})
	}
	return issues
}

func validationStatus(issues []ValidationIssue) string {
	if slices.ContainsFunc(issues, func(issue ValidationIssue) bool {
		return issue.Severity == IssueSeverityError
	}) {
		return validationStatusInvalid
	}
	return "valid"
}

func validationIssueForError(dir string, err error) (ValidationIssue, bool, error) {
	path := extensionManifestPath(dir)
	issue := ValidationIssue{
		Path:     path,
		Message:  err.Error(),
		Severity: IssueSeverityError,
	}
	if resourceErr, ok := errors.AsType[*resourceValidationError](err); ok && resourceErr != nil {
		issue.Path = strings.TrimSpace(resourceErr.Path)
		err = resourceErr.Err
	}

	if parseErr, ok := errors.AsType[toml.ParseError](err); ok {
		issue.Line = parseErr.Position.Line
		data, readErr := os.ReadFile(issue.Path)
		if readErr != nil {
			return ValidationIssue{}, false, fmt.Errorf("extension: read invalid source %q: %w", issue.Path, readErr)
		}
		issue.Column = sourceColumn(data, parseErr.Position.Start)
		return issue, true, nil
	}
	if syntaxErr, ok := errors.AsType[*json.SyntaxError](err); ok {
		data, readErr := os.ReadFile(issue.Path)
		if readErr != nil {
			return ValidationIssue{}, false, fmt.Errorf("extension: read invalid source %q: %w", issue.Path, readErr)
		}
		issue.Line, issue.Column = sourcePositionFromJSONOffset(data, syntaxErr.Offset)
		return issue, true, nil
	}
	if typeErr, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		issue.Field = typeErr.Field
		data, readErr := os.ReadFile(issue.Path)
		if readErr != nil {
			return ValidationIssue{}, false, fmt.Errorf("extension: read invalid source %q: %w", issue.Path, readErr)
		}
		issue.Line, issue.Column = sourcePositionFromJSONOffset(data, typeErr.Offset)
		return issue, true, nil
	}
	if validationErr, ok := errors.AsType[*ManifestValidationError](err); ok {
		issue.Field = validationErr.Field
		return issue, true, nil
	}
	if compatibilityErr, ok := errors.AsType[*ManifestCompatibilityError](err); ok && compatibilityErr != nil {
		issue.Field = manifestMinCompozyVersionKey
		return issue, true, nil
	}
	if notFoundErr, ok := errors.AsType[*ManifestNotFoundError](err); ok {
		issue.Path = strings.TrimSpace(notFoundErr.Dir)
		return issue, true, nil
	}
	return ValidationIssue{}, false, nil
}

func extensionManifestPath(dir string) string {
	root := strings.TrimSpace(dir)
	tomlPath := filepath.Join(root, manifestTOMLFileName)
	if info, err := os.Stat(tomlPath); err == nil && info.Mode().IsRegular() {
		return tomlPath
	}
	jsonPath := filepath.Join(root, manifestJSONFileName)
	if info, err := os.Stat(jsonPath); err == nil && info.Mode().IsRegular() {
		return jsonPath
	}
	return filepath.Join(root, agentPluginManifestFileName)
}

func sourcePosition(data []byte, offset int) (int, int) {
	if offset < 0 {
		offset = 0
	}
	if offset > len(data) {
		offset = len(data)
	}
	line := bytes.Count(data[:offset], []byte{'\n'}) + 1
	return line, sourceColumn(data, offset)
}

func sourcePositionFromJSONOffset(data []byte, offset int64) (int, int) {
	if offset <= 1 {
		return sourcePosition(data, 0)
	}
	byteOffset := min(offset-1, int64(len(data)))
	return sourcePosition(data, int(byteOffset))
}

func sourceColumn(data []byte, offset int) int {
	if offset < 0 {
		offset = 0
	}
	if offset > len(data) {
		offset = len(data)
	}
	lineStart := bytes.LastIndexByte(data[:offset], '\n') + 1
	return offset - lineStart + 1
}
