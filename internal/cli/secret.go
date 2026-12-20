package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/vault"
	"github.com/spf13/cobra"
)

const secretValueStdinFlag = "value-stdin"

type secretMutationRecord struct {
	Ref      string   `json:"ref"`
	Profile  string   `json:"profile"`
	Status   string   `json:"status"`
	Warnings []string `json:"warnings,omitempty"`
}

func newSecretCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{Use: appDiagnosticBundleSecretTerm, Short: "Manage credentials for the active profile"}
	cmd.AddCommand(newSecretSetCommand(deps), newSecretRemoveCommand(deps))
	return cmd
}

func newSecretSetCommand(deps commandDeps) *cobra.Command {
	var valueStdin bool
	var fromEnv string
	cmd := &cobra.Command{
		Use:   "set <providers/<provider>/<slot>|extensions/<extension>/<key>>",
		Short: "Set one write-only credential for the active profile",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			resolution, client, err := resolveSecretProfile(cmd, deps)
			if err != nil {
				return err
			}
			parsed, err := parseSecretPath(args[0])
			if err != nil {
				return err
			}
			ref, err := secretRefForProfile(resolution.Profile.Name, parsed)
			if err != nil {
				return err
			}
			value, err := readProfileSecretValue(cmd, deps, resolution.Profile.Name, fromEnv, valueStdin)
			if err != nil {
				return err
			}
			metadata, err := client.PutVaultSecret(cmd.Context(), PutVaultSecretRequest{
				Ref: ref, Kind: parsed.key, SecretValue: value,
			})
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, secretMutationBundle(resolution.Profile, parsed, metadata.Ref, "saved"))
		},
	}
	cmd.Flags().BoolVar(&valueStdin, secretValueStdinFlag, false, "Read the secret value from stdin")
	cmd.Flags().StringVar(&fromEnv, "from-env", "", "Import the value from an environment variable (user scope only)")
	return cmd
}

func newSecretRemoveCommand(deps commandDeps) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "rm <providers/<provider>/<slot>|extensions/<extension>/<key>>",
		Aliases: []string{cliRemoveAction},
		Short:   "Remove one credential from the active profile",
		Args:    exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			resolution, client, err := resolveSecretProfile(cmd, deps)
			if err != nil {
				return err
			}
			parsed, err := parseSecretPath(args[0])
			if err != nil {
				return err
			}
			ref, err := secretRefForProfile(resolution.Profile.Name, parsed)
			if err != nil {
				return err
			}
			if err := confirmProfileSecretRemoval(cmd, deps, resolution.Profile, parsed, yes); err != nil {
				return err
			}
			if err := client.DeleteVaultSecret(cmd.Context(), ref); err != nil {
				return err
			}
			return writeCommandOutput(cmd, secretMutationBundle(resolution.Profile, parsed, ref, lifecycleRemovedKey))
		},
	}
	cmd.Flags().BoolVarP(&yes, yesFlagName, "y", false, "Confirm removal without prompting")
	return cmd
}

func resolveSecretProfile(
	cmd *cobra.Command,
	deps commandDeps,
) (profileResolution, DaemonClient, error) {
	profiles, client, err := profileResolutionClientFromDeps(deps)
	if err != nil {
		return profileResolution{}, nil, err
	}
	resolution, err := resolveCommandProfile(cmd.Context(), cmd, deps, profiles, client)
	if err != nil {
		return profileResolution{}, nil, err
	}
	return resolution, client, nil
}

func secretRefForProfile(profileName string, parsed parsedSecretPath) (string, error) {
	profileName = strings.TrimSpace(profileName)
	if profileName == configDefaultKey {
		ref := "vault:" + parsed.raw
		if err := vault.ValidateSecretRef(ref); err != nil {
			return "", err
		}
		return ref, nil
	}
	prefix, err := vault.ProfileSecretOwnerPrefix(profileName, parsed.scope, parsed.owner)
	if err != nil {
		return "", err
	}
	ref := prefix + parsed.key
	if err := vault.ValidateProfileSecretRefAccess(ref, profileName); err != nil {
		return "", err
	}
	return ref, nil
}

type parsedSecretPath struct {
	raw   string
	scope string
	owner string
	key   string
}

func parseSecretPath(path string) (parsedSecretPath, error) {
	raw := strings.Trim(strings.TrimSpace(path), "/")
	segments := strings.Split(raw, "/")
	if len(segments) != 3 || (segments[0] != "providers" && segments[0] != "extensions") {
		return parsedSecretPath{}, cliErrorf(
			"cli: secret path must match providers/<provider>/<slot> or extensions/<extension>/<key>",
		)
	}
	return parsedSecretPath{raw: raw, scope: segments[0], owner: segments[1], key: segments[2]}, nil
}

func readProfileSecretValue(
	cmd *cobra.Command,
	deps commandDeps,
	profileName string,
	fromEnv string,
	valueStdin bool,
) (string, error) {
	fromEnv = strings.TrimSpace(fromEnv)
	if fromEnv != "" && valueStdin {
		return "", cliErrorf("cli: --from-env and --value-stdin are mutually exclusive")
	}
	if fromEnv != "" {
		if profileName != configDefaultKey {
			typed := &vault.ProfileSecretError{
				Code:    profileSecretEnvDenied,
				Message: "profile secrets must live in the vault — the process environment is shared by every profile",
				Action:  "pipe the value to compozy secret set --value-stdin",
				Cause:   vault.ErrProfileSecretEnvForbidden,
			}
			return "", newProfileSelectionError(typed.Code, typed.Message, typed.Action)
		}
		value := deps.getenv(fromEnv)
		if strings.TrimSpace(value) == "" {
			return "", cliErrorf("cli: environment variable %q is empty or unset", fromEnv)
		}
		return value, nil
	}
	if valueStdin {
		return readVaultSecretStdin(cmd)
	}
	reader := newExtensionSecretReader(cmd.InOrStdin(), cmd.ErrOrStderr(), deps.inputIsTerminal)
	return reader.Read(commandLabel(cmd, "Enter value"))
}

func confirmProfileSecretRemoval(
	cmd *cobra.Command,
	deps commandDeps,
	profile contract.Profile,
	parsed parsedSecretPath,
	yes bool,
) error {
	if yes || profile.WorkItems == 0 {
		return nil
	}
	mode, err := resolveInheritedOutputFormat(cmd)
	if err != nil {
		return err
	}
	if mode != OutputHuman || deps.inputIsTerminal == nil || !deps.inputIsTerminal(cmd.InOrStdin()) {
		return cliErrorf("cli: secret removal with owned work requires --yes")
	}
	provider := strings.TrimSpace(parsed.owner)
	fallback := "future runs fall back to the user credential"
	if profile.Name == configDefaultKey {
		fallback = "future runs have no saved credential"
	}
	if _, err := fmt.Fprintf(
		cmd.ErrOrStderr(),
		humanLabel("%s has %s %s — %s. Remove? [y/N] "),
		profile.Name,
		humanQuantity(int64(profile.WorkItems), "1 work item that may use", "%s work items that may use"),
		provider,
		humanLabel(fallback),
	); err != nil {
		return wrapCLIError("cli: write secret removal confirmation", err)
	}
	line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return wrapCLIError("cli: read secret removal confirmation", err)
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	if !promptYes(answer) {
		return cliErrorf("cli: secret removal declined")
	}
	return nil
}

func (format OutputFormat) profileSecretRemovalWarnings(profile contract.Profile, parsed parsedSecretPath) []string {
	if profile.WorkItems == 0 {
		return nil
	}
	provider := format.label("credential")
	if strings.TrimSpace(parsed.owner) != "" {
		provider = strings.TrimSpace(parsed.owner)
	}
	fallback := "future runs fall back to the user key"
	if profile.Name == configDefaultKey {
		fallback = "future runs have no saved credential"
	}
	if format == OutputHuman && usePortuguese() && profile.WorkItems == 1 {
		return []string{fmt.Sprintf(humanLabel("%s has 1 work item using %s — %s"),
			profile.Name, provider, humanLabel(fallback))}
	}
	return []string{fmt.Sprintf(
		format.label("%s has %s work items using %s — %s"),
		profile.Name,
		format.count(profile.WorkItems),
		provider,
		format.label(fallback),
	)}
}

func secretMutationBundle(profile contract.Profile, parsed parsedSecretPath, ref, status string) outputBundle {
	record := secretMutationRecord{Ref: ref, Profile: profile.Name, Status: status}
	if status == lifecycleRemovedKey {
		record.Warnings = OutputJSON.profileSecretRemovalWarnings(profile, parsed)
	}
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			rows := []keyValue{
				{Label: vaultRefValue, Value: record.Ref},
				{Label: sessionProfileValue, Value: record.Profile},
				{Label: vaultStatusValue, Value: humanLabel(record.Status)},
			}
			if len(record.Warnings) > 0 {
				warnings := OutputHuman.profileSecretRemovalWarnings(profile, parsed)
				rows = append(rows, keyValue{Label: "Warning", Value: strings.Join(warnings, "; ")})
			}
			return renderHumanSection("Profile Secret", rows), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"profile_secret",
				[]string{"ref", profileFlagName, automationStatusKey, "warnings"},
				[]string{record.Ref, record.Profile, record.Status, strings.Join(record.Warnings, "; ")},
			), nil
		},
	}
}
