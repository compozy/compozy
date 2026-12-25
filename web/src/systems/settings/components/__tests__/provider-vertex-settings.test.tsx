import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import type { SettingsProviderEntry } from "@/systems/settings";
import { vertexGeminiFixture } from "@/systems/settings/mocks/vertex-provider-fixture";
import { renderDialog } from "./provider-detail-dialog-harness";

const claudeEntry: SettingsProviderEntry = {
  name: "claude",
  default: true,
  command_available: true,
  settings: {
    enabled: true,
    command: "npx -y @agentclientprotocol/claude-agent-acp@latest",
    display_name: "Claude Code",
    harness: "acp",
    auth_mode: "native_cli",
    env_policy: "filtered",
    home_policy: "operator",
  },
  auth_status: {
    mode: "native_cli",
    env_policy: "filtered",
    home_policy: "operator",
    state: "needs_login",
    login: {
      configured: true,
      executable: "claude",
      presence: "present",
      recommended_action: "login",
      source: "auth_login_command",
    },
  },
  source_metadata: {
    available_targets: ["global-config"],
    effective_source: { kind: "builtin-provider", scope: "user" },
  },
};

const geminiEntry: SettingsProviderEntry = {
  name: "gemini",
  default: false,
  command_available: true,
  settings: {
    enabled: true,
    command: "gemini --acp",
    display_name: "Gemini CLI",
    harness: "acp",
    auth_mode: "native_cli",
    env_policy: "filtered",
    home_policy: "operator",
  },
  auth_status: {
    mode: "native_cli",
    env_policy: "filtered",
    home_policy: "operator",
    state: "unknown",
    login: {
      configured: false,
      presence: "unknown",
      recommended_action: "inspect",
    },
  },
  source_metadata: {
    available_targets: ["global-config"],
    effective_source: { kind: "builtin-provider", scope: "user" },
  },
};

const codexEntry: SettingsProviderEntry = {
  name: "codex",
  default: false,
  command_available: true,
  settings: {
    enabled: true,
    command: "codex-acp",
    display_name: "Codex",
    harness: "acp",
    auth_mode: "native_cli",
    env_policy: "filtered",
    home_policy: "operator",
  },
  source_metadata: {
    available_targets: ["global-config"],
    effective_source: { kind: "builtin-provider", scope: "user" },
  },
};

describe("ProviderDetailDialog Google Vertex AI settings", () => {
  it("Should hide Vertex AI controls for unsupported providers and pi_acp overlays", () => {
    const { unmount } = renderDialog({ mode: "edit", entry: codexEntry });
    expect(screen.queryByTestId("settings-providers-editor-vertex")).not.toBeInTheDocument();
    unmount();

    const piClaude: SettingsProviderEntry = {
      ...claudeEntry,
      name: "claude-pi",
      settings: {
        ...claudeEntry.settings,
        harness: "pi_acp",
        runtime_provider: "claude",
      },
    };
    renderDialog({ mode: "edit", entry: piClaude });
    expect(screen.queryByTestId("settings-providers-editor-vertex")).not.toBeInTheDocument();
  });

  it("Should keep the pending Vertex project when the language changes", async () => {
    const previous = getLocalePreference();
    try {
      setLocalePreference("en");
      const user = userEvent.setup();
      renderDialog({ mode: "edit", entry: claudeEntry });
      await user.click(screen.getByRole("switch", { name: "Use Google Vertex AI" }));
      const project = screen.getByTestId("settings-providers-editor-vertex-project-input");
      await user.type(project, "pending-project");
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(screen.getByRole("switch", { name: "Usar o Google Vertex AI" })).toBeChecked();
      expect(screen.getByPlaceholderText("meu-projeto-gcp")).toHaveValue("pending-project");
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should configure Claude on Vertex AI with ADC only and block Express Mode", async () => {
    const user = userEvent.setup();
    const onSubmitted = vi.fn();
    renderDialog({ mode: "edit", entry: claudeEntry, onSubmitted });

    const vertexSection = screen.getByTestId("settings-providers-editor-vertex");
    const toggle = within(vertexSection).getByRole("switch", { name: "Use Google Vertex AI" });
    expect(toggle).not.toBeChecked();
    expect(screen.queryByRole("textbox", { name: /Project ID/i })).not.toBeInTheDocument();

    await user.click(toggle);

    expect(toggle).toBeChecked();
    expect(
      screen.queryByTestId("settings-providers-editor-auth-status-command-input")
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("settings-providers-editor-auth-mode-none")
    ).not.toBeInTheDocument();
    expect(screen.getByRole("radio", { name: /^ADC\b/i })).toHaveAttribute("aria-checked", "true");
    const apiKeyOption = screen.getByRole("radio", { name: /API key .*Express Mode/i });
    expect(apiKeyOption).toBeDisabled();
    expect(vertexSection).toHaveTextContent("Claude on Google Vertex AI uses ADC.");
    expect(screen.getByTestId("provider-detail-save")).toBeDisabled();

    await user.type(screen.getByRole("textbox", { name: /Project ID/i }), "acme-vertex-prod");
    await user.type(screen.getByRole("textbox", { name: /Location \/ Region/i }), "us-east5");
    expect(screen.getByTestId("provider-detail-save")).toBeEnabled();

    const credsRef = screen.getByRole("textbox", { name: /Credentials file ref/i });
    await user.type(credsRef, "/etc/secrets/key.json");
    expect(screen.getByTestId("provider-detail-save")).toBeDisabled();
    expect(vertexSection).toHaveTextContent(/env:VAR or vault:providers/i);

    await user.clear(credsRef);
    await user.type(credsRef, "env:GOOGLE_APPLICATION_CREDENTIALS");
    expect(screen.getByTestId("provider-detail-save")).toBeEnabled();

    await user.click(screen.getByTestId("provider-detail-save"));
    expect(onSubmitted).toHaveBeenCalledWith(
      expect.objectContaining({
        settings: expect.objectContaining({
          vertex: {
            enabled: true,
            auth: "adc",
            project: "acme-vertex-prod",
            location: "us-east5",
            credentials_file_ref: "env:GOOGLE_APPLICATION_CREDENTIALS",
          },
        }),
      })
    );
  });

  it("Should remove the final additional credential without disabling Vertex", async () => {
    const user = userEvent.setup();
    const onSubmitted = vi.fn();
    const entry: SettingsProviderEntry = {
      ...vertexGeminiFixture,
      settings: {
        ...vertexGeminiFixture.settings,
        credential_slots: [
          {
            name: "aux",
            target_env: "AUX",
            secret_ref: "env:AUX",
            kind: "api_key",
            required: false,
          },
        ],
      },
    };
    renderDialog({ mode: "edit", entry, onSubmitted });
    await user.click(screen.getByRole("button", { name: "Remove credential slot 1" }));
    expect(screen.getByRole("switch", { name: "Use Google Vertex AI" })).toBeChecked();
    expect(screen.getByRole("radio", { name: /API key .*Express Mode/i })).toBeChecked();
    expect(screen.getByRole("textbox", { name: /API key ref/i })).toHaveValue(
      entry.settings.vertex?.api_key_ref
    );

    await user.click(screen.getByTestId("settings-providers-editor-add-credential-slot"));
    await user.click(screen.getByRole("button", { name: "Remove credential slot 1" }));
    expect(screen.getByRole("switch", { name: "Use Google Vertex AI" })).toBeChecked();

    await user.click(screen.getByTestId("provider-detail-save"));
    expect(onSubmitted).toHaveBeenCalledTimes(1);
    const settings = onSubmitted.mock.calls[0][0].settings;
    // Omitting untouched Vertex fields preserves the server's current binding.
    expect(settings).not.toHaveProperty("vertex");
    expect(settings).not.toHaveProperty("credential_slots");
    expect(settings).not.toHaveProperty("auth_mode");
  });

  it("Should configure Gemini Express Mode with reference-only API key and optional project/location", async () => {
    const user = userEvent.setup();
    const onSubmitted = vi.fn();
    renderDialog({
      mode: "edit",
      entry: {
        ...geminiEntry,
        settings: { ...geminiEntry.settings, auth_acp_method: "oauth-personal" },
      },
      onSubmitted,
    });

    await user.click(screen.getByRole("switch", { name: "Use Google Vertex AI" }));
    const apiKeyOption = screen.getByRole("radio", { name: /API key .*Express Mode/i });
    expect(apiKeyOption).toBeEnabled();

    await user.click(apiKeyOption);
    expect(apiKeyOption).toHaveAttribute("aria-checked", "true");
    expect(
      screen.queryByRole("textbox", { name: /Credentials file ref/i })
    ).not.toBeInTheDocument();

    const apiKeyRefInput = screen.getByRole("textbox", { name: /API key ref/i });
    expect(apiKeyRefInput).toHaveAttribute("aria-required", "true");
    expect(screen.getByTestId("provider-detail-save")).toBeDisabled();

    await user.type(apiKeyRefInput, "vault:providers/gemini/api-key");
    expect(screen.getByTestId("provider-detail-save")).toBeEnabled();

    const endpoint = screen.getByTestId("settings-providers-editor-vertex-express-endpoint-input");
    expect(endpoint).toHaveValue("");
    await user.type(endpoint, "http://example.invalid/models");
    expect(screen.getByTestId("provider-detail-save")).toBeDisabled();
    await user.clear(endpoint);
    await user.type(endpoint, "https://example.invalid/models");
    expect(screen.getByTestId("provider-detail-save")).toBeEnabled();

    await user.click(screen.getByTestId("provider-detail-save"));
    expect(onSubmitted).toHaveBeenCalledWith(
      expect.objectContaining({
        settings: expect.objectContaining({
          auth_acp_method: "",
          vertex: {
            enabled: true,
            auth: "api_key",
            api_key_ref: "vault:providers/gemini/api-key",
            express_discovery_endpoint: "https://example.invalid/models",
          },
        }),
      })
    );
  });

  it("Should show Vertex AI summary and reference-only technical details in inspect view", async () => {
    const user = userEvent.setup();
    const vertexClaude: SettingsProviderEntry = {
      ...claudeEntry,
      settings: {
        ...claudeEntry.settings,
        vertex: {
          enabled: true,
          auth: "adc",
          project: "acme-vertex-prod",
          location: "us-east5",
          credentials_file_ref: "vault:providers/claude/vertex_credentials_file",
        },
      },
    };
    renderDialog({ mode: "inspect", entry: vertexClaude });

    expect(screen.getByTestId("provider-detail-summary")).toHaveTextContent(
      "Google Vertex AI (ADC)"
    );

    await user.click(screen.getByRole("button", { name: "Technical details" }));

    expect(screen.getByTestId("inspect-vertex-enabled")).toHaveTextContent("Enabled");
    expect(screen.getByTestId("inspect-vertex-auth")).toHaveTextContent(
      "ADC (gcloud / Service Account)"
    );
    expect(screen.getByTestId("inspect-vertex-project")).toHaveTextContent("acme-vertex-prod");
    expect(screen.getByTestId("inspect-vertex-location")).toHaveTextContent("us-east5");
    expect(screen.getByTestId("inspect-vertex-credentials-file-ref")).toHaveTextContent(
      "vault:providers/claude/vertex_credentials_file"
    );
    expect(screen.queryByTestId("inspect-vertex-api-key-ref")).not.toBeInTheDocument();
  });

  it("Should show Express Mode API key ref in inspect view and omit Vertex section when unset", async () => {
    const user = userEvent.setup();
    const { unmount } = renderDialog({ mode: "inspect", entry: codexEntry });
    await user.click(screen.getByRole("button", { name: "Technical details" }));
    expect(screen.queryByTestId("inspect-vertex-enabled")).not.toBeInTheDocument();
    unmount();

    renderDialog({
      mode: "inspect",
      entry: {
        ...vertexGeminiFixture,
        auth_status: {
          state: "authenticated",
          unverified: true,
          mode: "bound_secret",
          home_policy: "operator",
          env_policy: "filtered",
          login: { configured: false, presence: "unknown", recommended_action: "inspect" },
        },
      },
    });

    expect(screen.getByTestId("provider-detail-summary")).toHaveTextContent(
      "Google Vertex AI (Express Mode API key)"
    );

    expect(screen.getByTestId("provider-detail-summary")).not.toHaveTextContent("Signed in");
    await user.click(screen.getByRole("button", { name: "Technical details" }));
    expect(screen.getByTestId("inspect-auth-status")).toHaveTextContent(
      "Configured, access unverified"
    );
    expect(screen.getByTestId("inspect-vertex-enabled")).toHaveTextContent("Enabled");
    expect(screen.getByTestId("inspect-vertex-auth")).toHaveTextContent("API key (Express Mode)");
    expect(screen.getByTestId("inspect-vertex-project")).toHaveTextContent("—");
    expect(screen.getByTestId("inspect-vertex-location")).toHaveTextContent("—");
    expect(screen.getByTestId("inspect-vertex-api-key-ref")).toHaveTextContent(
      "env:GOOGLE_API_KEY"
    );
  });
});
