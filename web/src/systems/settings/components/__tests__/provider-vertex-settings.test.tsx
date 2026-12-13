import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState, type ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import type { ProviderDraft, SettingsProviderEntry } from "@/systems/settings";
import {
  emptyProviderDraft,
  providerDraftFromEntry,
  providerDraftIsValid,
  providerDraftToRequest,
} from "@/systems/settings/lib/provider-draft";

import { ProviderDetailDialog } from "../provider-detail-dialog";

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

interface HarnessProps {
  mode: "inspect" | "edit" | "create";
  entry?: SettingsProviderEntry | null;
  initialDraft?: ProviderDraft;
  onSubmitted?: (body: ReturnType<typeof providerDraftToRequest>) => void;
}

function Harness({
  mode: initialMode,
  entry = null,
  initialDraft,
  onSubmitted = vi.fn(),
}: HarnessProps) {
  const [mode, setMode] = useState(initialMode);
  const [draft, setDraft] = useState<ProviderDraft>(
    () => initialDraft ?? (entry ? providerDraftFromEntry(entry) : emptyProviderDraft())
  );
  const canSave =
    mode === "inspect"
      ? true
      : providerDraftIsValid(draft, {
          mode,
          existingNames: entry ? [entry.name] : [],
        });

  return (
    <ProviderDetailDialog
      canSave={canSave}
      draft={mode === "inspect" ? null : draft}
      entry={entry}
      error={null}
      isDeleting={false}
      isSaving={false}
      mode={mode}
      onCancelEdit={() => setMode(current => (current === "edit" ? "inspect" : current))}
      onDraftChange={updater => setDraft(current => updater(current))}
      onOpenChange={vi.fn()}
      onRefreshCatalog={vi.fn()}
      onRequestDelete={vi.fn()}
      onSave={() => onSubmitted(providerDraftToRequest(draft))}
      onSwitchToEdit={() => {
        if (mode !== "inspect" || !entry) return;
        setDraft(providerDraftFromEntry(entry));
        setMode("edit");
      }}
      open
      warnings={undefined}
    />
  );
}

function renderDialog(props: HarnessProps) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
  return render(<Harness {...props} />, { wrapper });
}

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

  it("Should configure Claude on Vertex AI with ADC only and block Express Mode", async () => {
    const user = userEvent.setup();
    const onSubmitted = vi.fn();
    renderDialog({ mode: "edit", entry: claudeEntry, onSubmitted });

    const vertexSection = screen.getByTestId("settings-providers-editor-vertex");
    const toggle = within(vertexSection).getByRole("switch", { name: "Use Google Vertex AI" });
    expect(toggle).not.toBeChecked();
    expect(
      screen.queryByTestId("settings-providers-editor-vertex-project-input")
    ).not.toBeInTheDocument();

    await user.click(toggle);

    expect(toggle).toBeChecked();
    expect(screen.getByTestId("settings-providers-editor-vertex-auth-adc")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    const apiKeyOption = screen.getByTestId("settings-providers-editor-vertex-auth-api_key");
    expect(apiKeyOption).toBeDisabled();
    expect(vertexSection).toHaveTextContent("Claude on Google Vertex AI uses ADC.");
    expect(screen.getByTestId("provider-detail-save")).toBeDisabled();

    await user.type(
      screen.getByTestId("settings-providers-editor-vertex-project-input"),
      "acme-vertex-prod"
    );
    await user.type(
      screen.getByTestId("settings-providers-editor-vertex-location-input"),
      "us-east5"
    );
    expect(screen.getByTestId("provider-detail-save")).toBeEnabled();

    const credsRef = screen.getByTestId(
      "settings-providers-editor-vertex-credentials-file-ref-input"
    );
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

  it("Should configure Gemini Express Mode with reference-only API key and optional project/location", async () => {
    const user = userEvent.setup();
    const onSubmitted = vi.fn();
    renderDialog({ mode: "edit", entry: geminiEntry, onSubmitted });

    await user.click(screen.getByRole("switch", { name: "Use Google Vertex AI" }));
    const apiKeyOption = screen.getByTestId("settings-providers-editor-vertex-auth-api_key");
    expect(apiKeyOption).toBeEnabled();

    await user.click(apiKeyOption);
    expect(apiKeyOption).toHaveAttribute("aria-checked", "true");
    expect(
      screen.queryByTestId("settings-providers-editor-vertex-credentials-file-ref-input")
    ).not.toBeInTheDocument();

    const apiKeyRefInput = screen.getByTestId("settings-providers-editor-vertex-api-key-ref-input");
    expect(apiKeyRefInput).toHaveAttribute("aria-required", "true");
    expect(screen.getByTestId("provider-detail-save")).toBeDisabled();

    await user.type(apiKeyRefInput, "vault:providers/gemini/api-key");
    expect(screen.getByTestId("provider-detail-save")).toBeEnabled();

    await user.click(screen.getByTestId("provider-detail-save"));
    expect(onSubmitted).toHaveBeenCalledWith(
      expect.objectContaining({
        settings: expect.objectContaining({
          vertex: {
            enabled: true,
            auth: "api_key",
            api_key_ref: "vault:providers/gemini/api-key",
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

    const vertexGemini: SettingsProviderEntry = {
      ...geminiEntry,
      settings: {
        ...geminiEntry.settings,
        vertex: {
          enabled: true,
          auth: "api_key",
          api_key_ref: "env:GOOGLE_API_KEY",
        },
      },
    };
    renderDialog({ mode: "inspect", entry: vertexGemini });

    expect(screen.getByTestId("provider-detail-summary")).toHaveTextContent(
      "Google Vertex AI (Express Mode API key)"
    );

    await user.click(screen.getByRole("button", { name: "Technical details" }));
    expect(screen.getByTestId("inspect-vertex-enabled")).toHaveTextContent("Enabled");
    expect(screen.getByTestId("inspect-vertex-auth")).toHaveTextContent("API key (Express Mode)");
    expect(screen.getByTestId("inspect-vertex-project")).toHaveTextContent("—");
    expect(screen.getByTestId("inspect-vertex-location")).toHaveTextContent("—");
    expect(screen.getByTestId("inspect-vertex-api-key-ref")).toHaveTextContent(
      "env:GOOGLE_API_KEY"
    );
  });
});
