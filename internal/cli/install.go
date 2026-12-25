package cli

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/spf13/cobra"
)

const (
	installCommandKey = "install"
	installModelKey   = "model"
)

const (
	installAgentValue    = "Agent"
	installManagedValue  = "Managed"
	installManagerValue  = "Manager"
	installModelValue    = "Model"
	installProviderValue = "Provider"
	installAgentNameKey  = "agent_name"
	installManagedKey    = "managed"
)

var errInstallCanceled = cliErrorf("cli: install canceled")

type installWizardInput struct {
	Agent            string
	Permissions      string
	Providers        []string
	SelectedProvider string
	SuggestedModels  map[string]string
	ModelRequired    map[string]bool
}

type installWizardSelection struct {
	Provider string
	Model    string
}

type installRecord struct {
	AgentName    string `json:"agent_name"`
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	Permissions  string `json:"permissions"`
	ConfigFile   string `json:"config_file"`
	AgentFile    string `json:"agent_file"`
	CreatedAgent bool   `json:"created_agent"`
	Managed      bool   `json:"managed"`
	Manager      string `json:"manager,omitempty"`
}

type installWizardStep int

const (
	installWizardStepProvider installWizardStep = iota
	installWizardStepModel
	installWizardStepConfirm

	defaultInstallProvider = "claude"
	installWizardEnterKey  = "enter"
)

type installWizardModel struct {
	input      installWizardInput
	step       installWizardStep
	selected   int
	provider   string
	modelInput textinput.Model
	errText    string
	done       bool
	canceled   bool
}

func newInstallCommand(deps commandDeps) *cobra.Command {
	var provider string
	var model string

	cmd := &cobra.Command{
		Use:   installCommandKey,
		Short: "Bootstrap CompozyOS and create the default general agent",
		Example: `  # Create ~/.compozy/config.toml and ~/.compozy/agents/general/AGENT.md
  compozy install

  # Bootstrap non-interactively for automation
  compozy install --provider codex --model gpt-5.6-sol -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if os.Geteuid() == 0 && deps.getenv("SUDO_USER") != "" {
				return cliErrorf("cli: run compozy install as your own user without sudo")
			}
			homePaths, err := deps.resolveHome()
			if err != nil {
				return err
			}
			if err := deps.ensureHome(homePaths); err != nil {
				return err
			}

			cfg, err := compozyconfig.LoadGlobalConfig(homePaths)
			if err != nil {
				return err
			}

			selection, err := resolveInstallSelection(cmd, &cfg, provider, model, deps.runInstallWizard)
			if err != nil {
				return err
			}

			cfg, err = compozyconfig.SaveBootstrapConfig(homePaths, selection.Provider, selection.Model)
			if err != nil {
				return err
			}
			agentPath, createdAgent, err := compozyconfig.EnsureBootstrapAgent(homePaths)
			if err != nil {
				return err
			}
			record := installRecord{
				AgentName:    cfg.Defaults.Agent,
				Provider:     cfg.Defaults.Provider,
				Model:        cfg.Providers[cfg.Defaults.Provider].Models.Default,
				Permissions:  string(cfg.Permissions.Mode),
				ConfigFile:   homePaths.ConfigFile,
				AgentFile:    agentPath,
				CreatedAgent: createdAgent,
				Managed:      detectManagedState(deps).Managed,
				Manager:      detectManagedState(deps).Manager,
			}
			if err := writeCommandOutput(cmd, installBundle(record)); err != nil {
				return err
			}
			return handOffInstallToSignIn(cmd, deps)
		},
	}
	cmd.Flags().StringVar(&provider, cliProviderKey, "", "Default provider to configure without opening the wizard")
	cmd.Flags().StringVar(&model, installModelKey, "", "Default model to configure without opening the wizard")
	configureProfileIndependentFlag(cmd, "installation state is shared across profiles")
	return cmd
}

func resolveInstallSelection(
	cmd *cobra.Command,
	cfg *compozyconfig.Config,
	provider string,
	model string,
	runWizard installWizardRunner,
) (installWizardSelection, error) {
	if cmd == nil {
		return installWizardSelection{}, cliErrorf("cli: command is required")
	}
	if runWizard == nil {
		return installWizardSelection{}, cliErrorf("cli: install wizard runner is required")
	}

	input := buildInstallWizardInput(cfg)
	mode, err := resolveOutputFormat(cmd)
	if err != nil {
		return installWizardSelection{}, err
	}
	providerChanged := cmd.Flags().Changed(cliProviderKey)
	modelChanged := cmd.Flags().Changed(installModelKey)
	if providerChanged || modelChanged || mode != OutputHuman {
		return resolveNonInteractiveInstallSelection(input, provider, model)
	}
	return runWizard(cmd.Context(), input)
}

func resolveNonInteractiveInstallSelection(
	input installWizardInput,
	provider string,
	model string,
) (installWizardSelection, error) {
	selectedProvider := compozyconfig.CanonicalProviderName(provider)
	if selectedProvider == "" {
		selectedProvider = compozyconfig.CanonicalProviderName(input.SelectedProvider)
	}
	if selectedProvider == "" {
		return installWizardSelection{}, cliErrorf("cli: install provider is required")
	}

	selectedModel := cmp.Or(strings.TrimSpace(model), strings.TrimSpace(input.SuggestedModels[selectedProvider]))
	if selectedModel == "" && input.ModelRequired[selectedProvider] {
		return installWizardSelection{}, cliErrorf("cli: install model is required for provider %q",
			selectedProvider,
		)
	}

	return installWizardSelection{Provider: selectedProvider, Model: selectedModel}, nil
}

func buildInstallWizardInput(cfg *compozyconfig.Config) installWizardInput {
	seen := make(map[string]struct{})
	providers := make([]string, 0, len(cfg.Providers)+8)
	for name := range compozyconfig.BuiltinProviders() {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		providers = append(providers, name)
	}
	for name := range cfg.Providers {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		providers = append(providers, name)
	}
	slices.Sort(providers)

	suggestedModels := make(map[string]string, len(providers))
	modelRequired := make(map[string]bool, len(providers))
	for _, provider := range providers {
		resolved, err := cfg.ResolveProvider(provider)
		if err == nil {
			suggestedModels[provider] = strings.TrimSpace(resolved.Models.Default)
			modelRequired[provider] = installProviderRequiresModel(resolved)
			continue
		}
		configured := cfg.Providers[provider]
		suggestedModels[provider] = strings.TrimSpace(configured.Models.Default)
		modelRequired[provider] = installProviderRequiresModel(configured)
	}

	selectedProvider := compozyconfig.CanonicalProviderName(cfg.Defaults.Provider)
	if selectedProvider == "" {
		if _, ok := seen[defaultInstallProvider]; ok {
			selectedProvider = defaultInstallProvider
		}
	}
	if selectedProvider == "" && len(providers) > 0 {
		selectedProvider = providers[0]
	}

	return installWizardInput{
		Agent:            cfg.Defaults.Agent,
		Permissions:      string(cfg.Permissions.Mode),
		Providers:        providers,
		SelectedProvider: selectedProvider,
		SuggestedModels:  suggestedModels,
		ModelRequired:    modelRequired,
	}
}

func installProviderRequiresModel(provider compozyconfig.ProviderConfig) bool {
	return provider.RequiresRuntimeModel()
}

func installBundle(record installRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			status := "reused existing agent file"
			if record.CreatedAgent {
				status = "created bootstrap agent file"
			}
			return renderHumanSection("Install", []keyValue{
				{Label: installAgentValue, Value: stringOrDash(record.AgentName)},
				{Label: installProviderValue, Value: stringOrDash(record.Provider)},
				{Label: installModelValue, Value: stringOrDash(record.Model)},
				{Label: installPermissionsValue, Value: stringOrDash(humanLabel(record.Permissions))},
				{Label: "Config File", Value: stringOrDash(record.ConfigFile)},
				{Label: "Agent File", Value: stringOrDash(record.AgentFile)},
				{Label: "Agent Status", Value: humanLabel(status)},
				{Label: installManagedValue, Value: humanBool(record.Managed)},
				{Label: installManagerValue, Value: stringOrDash(record.Manager)},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject(installCommandKey, []string{
				installAgentNameKey,
				cliProviderKey,
				installModelKey,
				configPermissionsKey,
				"config_file",
				"agent_file",
				"created_agent",
				installManagedKey,
				"manager",
			}, []string{
				record.AgentName,
				record.Provider,
				record.Model,
				record.Permissions,
				record.ConfigFile,
				record.AgentFile,
				fmt.Sprintf("%t", record.CreatedAgent),
				fmt.Sprintf("%t", record.Managed),
				record.Manager,
			}), nil
		},
	}
}

func runInstallWizard(_ context.Context, input installWizardInput) (installWizardSelection, error) {
	program := tea.NewProgram(newInstallWizardModel(input))
	finalModel, err := program.Run()
	if err != nil {
		return installWizardSelection{}, wrapCLIError("cli: run install wizard", err)
	}

	model, ok := finalModel.(*installWizardModel)
	if !ok {
		return installWizardSelection{}, cliErrorf("cli: install wizard returned unexpected model")
	}
	if model.canceled {
		return installWizardSelection{}, errInstallCanceled
	}
	if !model.done {
		return installWizardSelection{}, cliErrorf("cli: install wizard did not complete")
	}

	return installWizardSelection{
		Provider: strings.TrimSpace(model.provider),
		Model:    strings.TrimSpace(model.modelInput.Value()),
	}, nil
}

func newInstallWizardModel(input installWizardInput) *installWizardModel {
	input.Agent = cmp.Or(input.Agent, compozyconfig.DefaultAgentName)
	input.Permissions = cmp.Or(input.Permissions, string(compozyconfig.PermissionModeApproveAll))
	modelInput := textinput.New()
	modelInput.Prompt = humanLabel("model> ")
	modelInput.Placeholder = humanLabel("default model")
	modelInput.Focus()

	selected := 0
	for i, provider := range input.Providers {
		if provider == input.SelectedProvider {
			selected = i
			break
		}
	}

	return &installWizardModel{
		input:      input,
		step:       installWizardStepProvider,
		selected:   selected,
		modelInput: modelInput,
	}
}

func (m *installWizardModel) Init() tea.Cmd {
	return textinput.Blink
}

func (m *installWizardModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if ok {
		if keyMsg.String() == "ctrl+c" {
			m.canceled = true
			return m, tea.Quit
		}

		switch m.step {
		case installWizardStepProvider:
			return m.updateProviderStep(keyMsg)
		case installWizardStepModel:
			return m.updateModelStep(keyMsg)
		case installWizardStepConfirm:
			return m.updateConfirmStep(keyMsg)
		}
	}

	if m.step != installWizardStepModel {
		return m, nil
	}

	var cmd tea.Cmd
	m.modelInput, cmd = m.modelInput.Update(msg)
	return m, cmd
}

func (m *installWizardModel) View() tea.View {
	var builder strings.Builder

	builder.WriteString(humanLabel("CompozyOS Install\n"))
	builder.WriteString("===========\n\n")

	switch m.step {
	case installWizardStepProvider:
		builder.WriteString(humanLabel("Select the default provider for the bootstrap `general` agent.\n\n"))
		for i, provider := range m.input.Providers {
			cursor := "  "
			if i == m.selected {
				cursor = "> "
			}
			builder.WriteString(cursor + provider + "\n")
		}
		builder.WriteString(humanLabel("\nUse up/down or j/k, press Enter to continue, Ctrl+C to cancel.\n"))
	case installWizardStepModel:
		builder.WriteString(humanLabel("Selected provider: ") + m.provider + "\n")
		if m.modelRequired() {
			builder.WriteString(humanLabel("Enter the default model for this provider.\n\n"))
		} else {
			builder.WriteString(
				humanLabel("Enter a default model, or leave blank for the provider-managed default.\n\n"),
			)
		}
		builder.WriteString(m.modelInput.View() + "\n")
		builder.WriteString(humanLabel("\nPress Enter to continue, Esc to go back, Ctrl+C to cancel.\n"))
	case installWizardStepConfirm:
		builder.WriteString(humanLabel("Review the bootstrap configuration.\n\n"))
		builder.WriteString(humanLabel("Agent:       ") + m.input.Agent + "\n")
		builder.WriteString("Provider:    " + m.provider + "\n")
		builder.WriteString(humanLabel("Model:       ") + stringOrDash(strings.TrimSpace(m.modelInput.Value())) + "\n")
		builder.WriteString(
			humanLabel("Permissions: ") + humanLabel(m.input.Permissions) + "\n",
		)
		builder.WriteString(
			humanLabel(
				"\nPress Enter to write ~/.compozy/config.toml and ensure ~/.compozy/agents/general/AGENT.md.\n",
			),
		)
		builder.WriteString(humanLabel("Press Esc to edit the model, or Ctrl+C to cancel.\n"))
	}

	if strings.TrimSpace(m.errText) != "" {
		builder.WriteString(humanLabel("\nError: ") + humanLabel(m.errText) + "\n")
	}

	return tea.NewView(builder.String())
}

func (m *installWizardModel) updateProviderStep(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		if m.selected > 0 {
			m.selected--
		}
	case "down", "j":
		if m.selected < len(m.input.Providers)-1 {
			m.selected++
		}
	case installWizardEnterKey:
		if len(m.input.Providers) == 0 {
			m.errText = "no providers available"
			return m, nil
		}
		m.provider = m.input.Providers[m.selected]
		m.modelInput.SetValue(m.input.SuggestedModels[m.provider])
		m.modelInput.Focus()
		m.errText = ""
		m.step = installWizardStepModel
		return m, textinput.Blink
	}
	return m, nil
}

func (m *installWizardModel) updateModelStep(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.errText = ""
		m.step = installWizardStepProvider
		return m, nil
	case installWizardEnterKey:
		if strings.TrimSpace(m.modelInput.Value()) == "" && m.modelRequired() {
			m.errText = "model is required"
			return m, nil
		}
		m.errText = ""
		m.step = installWizardStepConfirm
		return m, nil
	}

	var cmd tea.Cmd
	m.modelInput, cmd = m.modelInput.Update(msg)
	return m, cmd
}

func (m *installWizardModel) modelRequired() bool {
	return m.input.ModelRequired[strings.TrimSpace(m.provider)]
}

func (m *installWizardModel) updateConfirmStep(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.errText = ""
		m.step = installWizardStepModel
		m.modelInput.Focus()
		return m, textinput.Blink
	case installWizardEnterKey:
		m.done = true
		return m, tea.Quit
	}
	return m, nil
}
