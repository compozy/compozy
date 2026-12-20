package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/spf13/cobra"
)

const (
	windowManagerWorkspaceFlag    = "workspace"
	windowManagerAppFlag          = "app"
	cliRevisionKey                = "revision"
	windowManagerClientFlag       = "client"
	windowManagerOriginFlag       = "origin"
	windowManagerActorIDFlag      = "actor-id"
	windowManagerRectFlag         = "rect"
	windowManagerPayloadFlag      = "payload"
	windowManagerPayloadFile      = "payload-file"
	windowManagerDocumentFile     = "file"
	windowManagerCLIOrigin        = "cli"
	windowManagerCreateKey        = "create"
	windowManagerDeleteKey        = "delete"
	windowManagerListKey          = "list"
	windowManagerUpdateKey        = "update"
	windowManagerSwitchKey        = "switch"
	windowManagerPreviewKey       = "preview"
	windowManagerOpenKey          = "open"
	windowManagerNavigateKey      = "navigate"
	windowManagerFocusKey         = "focus"
	windowManagerMoveKey          = "move"
	windowManagerResizeKey        = "resize"
	windowManagerArrangeKey       = "arrange"
	windowManagerArrangementFlag  = "arrangement"
	windowManagerFrameFlag        = "frame"
	windowManagerGroupFlag        = "group"
	windowManagerResourceFlag     = "resource"
	windowManagerKeepFramesFlag   = "keep-frames"
	windowManagerDiagnostics      = "diagnostics"
	windowManagerNameField        = "name"
	windowManagerDesktopID        = "desktop_id"
	windowManagerValidField       = "valid"
	windowManagerNameHeader       = cliNameHeader
	windowManagerDiagnosticsLabel = "Diagnostics"
	windowManagerPathnameFlag     = "pathname"
	windowManagerSearchJSONFlag   = "search-json"
)

type windowManagerMutationFlags struct {
	workspace string
	revision  uint64
	clientID  string
	origin    string
	actorID   string
}

func requiredWindowManagerRoute(
	cmd *cobra.Command,
	pathname string,
	searchJSON string,
) (windowmanager.RouteIntent, error) {
	pathname, err := requiredWindowManagerFlag(pathname, windowManagerPathnameFlag)
	if err != nil {
		return windowmanager.RouteIntent{}, err
	}
	if !cmd.Flags().Changed(windowManagerSearchJSONFlag) {
		return windowmanager.RouteIntent{}, cliErrorf("cli: --search-json is required")
	}
	var search windowmanager.RouteSearch
	if err := decodeStrictWindowManagerJSON([]byte(searchJSON), &search); err != nil {
		return windowmanager.RouteIntent{}, newWindowManagerCLIValidationError(
			windowManagerCLIValidationInvalidValue,
			windowManagerSearchJSONFlag,
			wrapCLIError("cli: decode --search-json", err),
		)
	}
	route, err := windowmanager.CanonicalRouteIntent(
		windowmanager.RouteIntent{Pathname: pathname, Search: search},
	)
	if err != nil {
		return windowmanager.RouteIntent{}, newWindowManagerCLIValidationError(
			windowManagerCLIValidationInvalidValue,
			windowManagerPathnameFlag,
			windowManagerRouteError(err),
		)
	}
	return route, nil
}

func addWindowManagerRouteFlags(cmd *cobra.Command, pathname *string, searchJSON *string) {
	cmd.Flags().StringVar(pathname, windowManagerPathnameFlag, "", "Absolute application pathname")
	cmd.Flags().StringVar(searchJSON, windowManagerSearchJSONFlag, "", "Route search state as a JSON object")
}

func (flags *windowManagerMutationFlags) add(cmd *cobra.Command) {
	cmd.Flags().
		StringVar(&flags.workspace, windowManagerWorkspaceFlag, "", "Override workspace (ID, name, or path)")
	cmd.Flags().Uint64Var(&flags.revision, cliRevisionKey, 0, "Expected workspace revision")
	cmd.Flags().StringVar(&flags.clientID, windowManagerClientFlag, "", "Connected presentation client ID")
	cmd.Flags().StringVar(&flags.origin, windowManagerOriginFlag, windowManagerCLIOrigin, "Command origin label")
	cmd.Flags().StringVar(&flags.actorID, windowManagerActorIDFlag, "", "Optional actor identifier")
}

func (flags windowManagerMutationFlags) request(
	cmd *cobra.Command,
	deps commandDeps,
	commandID contract.WindowManagerCommandID,
	payload any,
) (contract.WindowManagerCommandRequest, error) {
	revision, err := requiredWindowManagerRevision(cmd, flags.revision)
	if err != nil {
		return contract.WindowManagerCommandRequest{}, err
	}
	clientID, err := optionalWindowManagerID[windowmanager.ClientID](cmd, windowManagerClientFlag, flags.clientID)
	if err != nil {
		return contract.WindowManagerCommandRequest{}, err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return contract.WindowManagerCommandRequest{}, wrapCLIError("cli: encode %s payload", err, commandID)
	}
	_, workspace, err := windowManagerClientAndWorkspace(cmd, deps, flags.workspace)
	if err != nil {
		return contract.WindowManagerCommandRequest{}, err
	}
	return contract.WindowManagerCommandRequest{
		WorkspaceID:      windowmanager.WorkspaceID(workspace),
		CommandID:        commandID,
		ExpectedRevision: revision,
		ClientID:         clientID,
		Actor: contract.WindowManagerActor{
			Kind: windowManagerCLIOrigin,
			ID:   strings.TrimSpace(flags.actorID),
		},
		Origin:  strings.TrimSpace(flags.origin),
		Payload: raw,
	}, nil
}

func executeWindowManagerCommand(
	cmd *cobra.Command,
	deps commandDeps,
	request contract.WindowManagerCommandRequest,
) (contract.WindowManagerResult, error) {
	client, err := windowManagerClientFromDeps(deps)
	if err != nil {
		return contract.WindowManagerResult{}, err
	}
	result, err := client.ExecuteWindowManagerCommand(cmd.Context(), string(request.WorkspaceID), request)
	if err == nil {
		warnWindowManagerDeprecations(cmd, result.Deprecations)
	}
	return result, err
}

func windowManagerClientFromDeps(deps commandDeps) (WindowManagerClient, error) {
	client, err := clientFromDeps(deps)
	if err != nil {
		return nil, err
	}
	windowManagerClient, ok := client.(WindowManagerClient)
	if !ok {
		return nil, cliErrorf("cli: window-manager client is unavailable")
	}
	return windowManagerClient, nil
}

func windowManagerClientAndWorkspace(
	cmd *cobra.Command,
	deps commandDeps,
	workspaceRef string,
) (WindowManagerClient, string, error) {
	client, err := windowManagerClientFromDeps(deps)
	if err != nil {
		return nil, "", err
	}
	resolution, err := resolveCommandWorkspace(
		cmd.Context(),
		cmd,
		deps,
		client,
		workspaceResolutionRequest{FlagRef: workspaceRef},
	)
	if err != nil {
		return nil, "", err
	}
	return client, resolution.ID, nil
}

func requiredWindowManagerFlag(value string, name string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", newWindowManagerCLIValidationError(
			windowManagerCLIValidationRequired,
			name,
			cliErrorf("cli: --%s is required", name),
		)
	}
	return trimmed, nil
}

func requiredWindowManagerRevision(
	cmd *cobra.Command,
	value uint64,
) (*contract.WindowManagerRevision, error) {
	if !cmd.Flags().Changed(cliRevisionKey) {
		return nil, newWindowManagerCLIValidationError(
			windowManagerCLIValidationRequired,
			cliRevisionKey,
			cliErrorf("cli: --revision is required"),
		)
	}
	if value > uint64(contract.WindowManagerMaxSafeRevision) {
		return nil, cliErrorf("cli: --revision must not exceed %d",
			contract.WindowManagerMaxSafeRevision,
		)
	}
	return new(contract.WindowManagerRevision(value)), nil
}

func optionalWindowManagerRevision(
	cmd *cobra.Command,
	flagName string,
	value uint64,
) (*contract.WindowManagerRevision, error) {
	if !cmd.Flags().Changed(flagName) {
		return nil, nil
	}
	if value > uint64(contract.WindowManagerMaxSafeRevision) {
		return nil, cliErrorf("cli: --%s must not exceed %d", flagName, contract.WindowManagerMaxSafeRevision)
	}
	return new(contract.WindowManagerRevision(value)), nil
}

func optionalWindowManagerID[T ~string](
	cmd *cobra.Command,
	flagName string,
	value string,
) (*T, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		if cmd.Flags().Changed(flagName) {
			return nil, newWindowManagerCLIValidationError(
				windowManagerCLIValidationInvalidValue,
				flagName,
				cliErrorf("cli: --%s must not be blank", flagName),
			)
		}
		return nil, nil
	}
	return new(T(trimmed)), nil
}

func requiredWindowManagerClient(flags windowManagerMutationFlags) error {
	if strings.TrimSpace(flags.clientID) == "" {
		return newWindowManagerCLIValidationError(
			windowManagerCLIValidationRequired,
			windowManagerClientFlag,
			cliErrorf("cli: --client is required for presentation commands"),
		)
	}
	return nil
}

func readWindowManagerDocument(cmd *cobra.Command, file string) (contract.WindowManagerLayoutDocument, error) {
	data, err := readWindowManagerJSONFile(cmd, file, "layout document")
	if err != nil {
		return contract.WindowManagerLayoutDocument{}, err
	}
	var document contract.WindowManagerLayoutDocument
	if err := decodeStrictWindowManagerJSON(data, &document); err != nil {
		return contract.WindowManagerLayoutDocument{}, wrapCLIError("cli: decode layout document", err)
	}
	for _, entry := range document.InputDeprecations {
		key, config := strings.CutPrefix(entry.Surface, configWindowManagerKey+".")
		if config && entry.Message == windowmanager.RetiredConfigWarning(key, false) {
			warnRetiredWindowManagerConfig(cmd, key, false)
			continue
		}
		cmd.PrintErrln(commandLabel(cmd, entry.Message))
	}
	return document, nil
}

func readWindowManagerPayload(cmd *cobra.Command, inline string, file string) (json.RawMessage, error) {
	inlineChanged := cmd.Flags().Changed(windowManagerPayloadFlag)
	fileChanged := cmd.Flags().Changed(windowManagerPayloadFile)
	if inlineChanged == fileChanged {
		return nil, cliErrorf("cli: exactly one of --payload or --payload-file is required")
	}
	data := []byte(inline)
	if fileChanged {
		var err error
		data, err = readWindowManagerJSONFile(cmd, file, "command payload")
		if err != nil {
			return nil, err
		}
	}
	var object map[string]json.RawMessage
	if err := decodeStrictWindowManagerJSON(data, &object); err != nil {
		return nil, wrapCLIError("cli: decode command payload", err)
	}
	if object == nil {
		return nil, cliErrorf("cli: command payload must be a JSON object")
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, data); err != nil {
		return nil, wrapCLIError("cli: compact command payload", err)
	}
	return json.RawMessage(compact.Bytes()), nil
}

func readWindowManagerJSONFile(cmd *cobra.Command, file string, label string) ([]byte, error) {
	path := strings.TrimSpace(file)
	if path == "" {
		return nil, &cliContextError{label: fmt.Sprintf("cli: --file is required for %s", label)}
	}
	if path == "-" {
		data, err := io.ReadAll(cmd.InOrStdin())
		if err != nil {
			return nil, wrapCLIError(fmt.Sprintf("cli: read %s from stdin", label), err)
		}
		return data, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, wrapCLIError(fmt.Sprintf("cli: read %s file", label), err)
	}
	return data, nil
}

func decodeStrictWindowManagerJSON(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err != nil {
			return err
		}
		return cliErrorf("multiple JSON values are not allowed")
	}
	return nil
}

func optionalWindowManagerRect(cmd *cobra.Command, raw string) (*windowmanager.NormalizedRect, error) {
	return optionalWindowManagerNormalizedRect(cmd, windowManagerRectFlag, raw)
}

func optionalWindowManagerNormalizedRect(
	cmd *cobra.Command,
	flagName string,
	raw string,
) (*windowmanager.NormalizedRect, error) {
	if !cmd.Flags().Changed(flagName) {
		return nil, nil
	}
	rect, err := parseWindowManagerRectValue(flagName, raw)
	if err != nil {
		return nil, err
	}
	return &rect, nil
}

func parseWindowManagerRectValue(flagName, raw string) (windowmanager.NormalizedRect, error) {
	parts := strings.Split(raw, ",")
	if len(parts) != 4 {
		return windowmanager.NormalizedRect{}, cliErrorf("cli: --%s must be x,y,width,height in normalized coordinates",
			flagName,
		)
	}
	values := make([]float64, 4)
	for index, part := range parts {
		value, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return windowmanager.NormalizedRect{}, cliErrorf("cli: --%s coordinate %q is invalid", flagName, part)
		}
		values[index] = value
	}
	rect := windowmanager.NormalizedRect{X: values[0], Y: values[1], Width: values[2], Height: values[3]}
	if rect.X < 0 || rect.Y < 0 || rect.Width <= 0 || rect.Height <= 0 ||
		rect.X+rect.Width > 1 || rect.Y+rect.Height > 1 {
		return windowmanager.NormalizedRect{}, newWindowManagerCLIValidationError(
			windowManagerCLIValidationOutOfBounds,
			flagName,
			cliErrorf("cli: --%s must be positive and contained in the normalized unit square", flagName),
		)
	}
	return rect, nil
}

func requiredWindowManagerIDs(values []string, flagName string) ([]windowmanager.WindowID, error) {
	result := make([]windowmanager.WindowID, 0, len(values))
	seen := make(map[windowmanager.WindowID]struct{}, len(values))
	for _, value := range values {
		id := windowmanager.WindowID(strings.TrimSpace(value))
		if id == "" {
			return nil, cliErrorf("cli: --%s must not contain a blank ID", flagName)
		}
		if _, exists := seen[id]; exists {
			return nil, cliErrorf("cli: --%s contains duplicate ID %q", flagName, id)
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	if len(result) == 0 {
		return nil, cliErrorf("cli: at least one --%s is required", flagName)
	}
	return result, nil
}

func isWindowManagerCommandID(value contract.WindowManagerCommandID) bool {
	return slices.Contains(contract.WindowManagerCommandIDValues(), string(value))
}
