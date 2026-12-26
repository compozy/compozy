import { LocaleProvider } from "@compozy/i18n/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState, type ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { ProviderDetailDialog } from "../provider-detail-dialog";
import {
  emptyProviderDraft,
  providerDraftFromEntry,
  withProviderAuthMode,
} from "@/systems/settings/lib/provider-draft";
import type { ProviderAdapter } from "@/systems/providers";
import type { ProviderDraft, SettingsProviderEntry } from "@/systems/settings";

const nativeProvider: SettingsProviderEntry = {
  name: "codex",
  default: false,
  command_available: true,
  settings: {
    enabled: true,
    command: "npx -y @agentclientprotocol/codex-acp@latest",
    display_name: "Codex",
    models: { default: "gpt-5.6-sol", curated: [{ id: "gpt-5.6-sol" }] },
    harness: "acp",
    auth_mode: "native_cli",
    env_policy: "filtered",
    home_policy: "operator",
    auth_status_command: "codex auth status",
  },
  auth_status: {
    mode: "native_cli",
    env_policy: "filtered",
    home_policy: "operator",
    state: "needs_login",
    login: {
      configured: true,
      executable: "codex",
      presence: "present",
      recommended_action: "login",
      source: "auth_login_command",
    },
  },
  source_metadata: {
    available_targets: ["global-config"],
    effective_source: { kind: "global-config", scope: "user" },
  },
};

const boundSecretProvider: SettingsProviderEntry = {
  name: "openrouter",
  default: false,
  command_available: true,
  settings: {
    enabled: true,
    command: "npx -y pi-acp@latest",
    display_name: "OpenRouter",
    models: { default: "openai/gpt-5.4", curated: [{ id: "openai/gpt-5.4" }] },
    harness: "pi_acp",
    runtime_provider: "openrouter",
    auth_mode: "bound_secret",
    env_policy: "filtered",
    home_policy: "operator",
    credential_slots: [
      {
        name: "api_key",
        target_env: "OPENROUTER_API_KEY",
        secret_ref: "vault:providers/openrouter/api-key",
        kind: "api_key",
        required: true,
      },
    ],
  },
  credentials: [
    {
      name: "api_key",
      target_env: "OPENROUTER_API_KEY",
      secret_ref: "vault:providers/openrouter/api-key",
      present: true,
      required: true,
    },
  ],
  source_metadata: {
    available_targets: ["global-config"],
    effective_source: { kind: "global-config", scope: "user" },
  },
};

const nativeACPProvider: SettingsProviderEntry = {
  name: "agy",
  default: false,
  command_available: true,
  settings: {
    enabled: true,
    command: "agy acp",
    display_name: "Google Antigravity",
    models: { default: "", curated: [] },
    harness: "acp",
    auth_mode: "native_cli",
    env_policy: "filtered",
    home_policy: "operator",
    auth_status_command: "",
    auth_acp_method: "oauth-personal",
  },
  auth_status: {
    mode: "native_cli",
    env_policy: "filtered",
    home_policy: "operator",
    state: "unknown",
    code: "provider_classification_unknown",
    message:
      "Provider owns authentication through its native CLI; run a provider auth probe for live status.",
    login: {
      configured: true,
      executable: "agy",
      presence: "present",
      recommended_action: "inspect",
      source: "auth_acp_method",
    },
  },
  source_metadata: {
    available_targets: ["global-config"],
    effective_source: { kind: "builtin-provider", scope: "user" },
  },
};

interface HarnessProps {
  mode: "inspect" | "edit" | "create";
  entry?: SettingsProviderEntry | null;
  liveEntry?: SettingsProviderEntry | null;
  initialDraft?: ProviderDraft;
  onSave?: () => void;
}

/**
 * Mirrors the page hook's inspector state machine so tab and footer entry
 * points are exercised through the transition they actually drive.
 */
function Harness({
  mode: initialMode,
  entry = null,
  liveEntry,
  initialDraft,
  onSave = vi.fn(),
}: HarnessProps) {
  const [mode, setMode] = useState(initialMode);
  const [draft, setDraft] = useState<ProviderDraft>(initialDraft ?? emptyProviderDraft());
  return (
    <ProviderDetailDialog
      canSave
      draft={mode === "inspect" ? null : draft}
      entry={entry}
      error={null}
      isDeleting={false}
      isSaving={false}
      liveEntry={liveEntry}
      mode={mode}
      onCancelEdit={() => setMode(current => (current === "edit" ? "inspect" : current))}
      onDraftChange={updater => setDraft(current => updater(current))}
      onOpenChange={vi.fn()}
      onRefreshCatalog={vi.fn()}
      onRequestDelete={vi.fn()}
      onSave={onSave}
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

function dialog() {
  return screen.getByTestId("provider-detail-dialog");
}

describe("ProviderDetailDialog enabled switch", () => {
  // S3: the switch sits in the header area for an existing provider, never on create; on the
  // default provider it is inactive (UT-032, dialog half).
  it("Should show the Enabled switch for an existing provider and lock it on the default", () => {
    const { unmount } = renderDialog({ mode: "inspect", entry: nativeProvider });
    const toggle = within(dialog()).getByRole("switch", { name: "Codex enabled" });
    expect(toggle).toBeChecked();
    expect(toggle).not.toHaveAttribute("data-disabled");
    unmount();

    renderDialog({ mode: "inspect", entry: { ...nativeProvider, default: true } });
    expect(within(dialog()).getByRole("switch", { name: "Codex enabled" })).toHaveAttribute(
      "data-disabled"
    );
    expect(screen.getByTestId("provider-detail-enabled-locked")).toBeInTheDocument();
    expect(within(dialog()).getByRole("button", { name: "Why Codex stays enabled" })).toBeEnabled();
  });

  it("Should show the live status in the header while Configure keeps its baseline", () => {
    const disabled = {
      ...nativeProvider,
      settings: { ...nativeProvider.settings, enabled: false },
    };
    renderDialog({ mode: "edit", entry: nativeProvider, liveEntry: disabled });
    expect(screen.getByTestId("provider-detail-status")).toHaveTextContent("Disabled");
  });

  it("Should leave the switch out of create", () => {
    renderDialog({ mode: "create" });
    expect(within(dialog()).queryByRole("switch", { name: /enabled/i })).toBeNull();
  });
});

describe("ProviderDetailDialog", () => {
  it("Should render the create header and safe native credential controls", () => {
    renderDialog({ mode: "create" });

    const header = dialog().querySelector('[data-slot="entity-dialog-header"]');
    expect(header).not.toBeNull();
    expect(header?.querySelector('[data-slot="entity-dialog-header-icon"]')).not.toBeNull();
    expect(screen.getByTestId("provider-detail-title")).toHaveTextContent("Create provider");
    // The title already names the entity, so create carries no redundant eyebrow.
    expect(within(dialog()).queryByText("Provider")).toBeNull();
    expect(within(dialog()).getByText("Connect an agent app to CompozyOS.")).toBeInTheDocument();
    // A provider surface configures a provider; it never chooses a runtime.
    expect(dialog().querySelector('[data-slot="runtime-selector"]')).toBeNull();
    expect(screen.queryByTestId("runtime-selector-trigger")).not.toBeInTheDocument();

    expect(
      screen.queryByTestId("settings-providers-editor-credential-slots")
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("settings-providers-editor-credential-slot-0")
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("settings-providers-editor-auth-login-command-input")
    ).not.toBeInTheDocument();
    expect(screen.getByTestId("settings-providers-editor-auth-login-descriptor")).toHaveTextContent(
      "Not configured"
    );
    expect(screen.getByTestId("settings-providers-editor-auth-status-command-input")).toBeVisible();
  });

  it("Should reveal credential slots only after auth ownership becomes bound_secret", async () => {
    const user = userEvent.setup();
    renderDialog({ mode: "create" });

    await user.click(screen.getByTestId("settings-providers-editor-auth-mode-bound_secret"));

    expect(screen.getByTestId("settings-providers-editor-credential-slot-0")).toBeVisible();
    expect(
      screen.getByTestId("settings-providers-editor-credential-slot-0-target-env-input")
    ).toBeVisible();
    const warning = /clears credential slots and unsaved keys from this draft/i;
    expect(screen.getByText(warning)).toBeVisible();
    // An arrow key changes the mode at once, so the chosen card must carry the warning too.
    expect(
      screen.getByTestId("settings-providers-editor-auth-mode-bound_secret")
    ).toHaveAccessibleDescription(warning);
    expect(
      screen.getByTestId("settings-providers-editor-auth-mode-native_cli")
    ).toHaveAccessibleDescription(warning);
    expect(
      screen.getByTestId("settings-providers-editor-auth-mode-none")
    ).toHaveAccessibleDescription(warning);
    // Leaving the mode takes the slots with it — the daemon rejects them elsewhere.
    await user.click(screen.getByTestId("settings-providers-editor-auth-mode-native_cli"));
    expect(screen.queryByText(warning)).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("settings-providers-editor-credential-slot-0")
    ).not.toBeInTheDocument();
  });

  it("Should offer a write input only for a vault-backed credential ref", async () => {
    const user = userEvent.setup();
    renderDialog({
      mode: "create",
      initialDraft: withProviderAuthMode(emptyProviderDraft(), "bound_secret"),
    });

    const secretRef = screen.getByTestId(
      "settings-providers-editor-credential-slot-0-secret-ref-input"
    );
    await user.click(secretRef);
    await user.paste("env:OPENAI_API_KEY");
    expect(
      screen.getByTestId("settings-providers-editor-credential-slot-0-value-unavailable")
    ).toBeVisible();
    expect(screen.queryByLabelText("Credential value")).not.toBeInTheDocument();

    await user.clear(secretRef);
    await user.paste("vault:providers/openai/api-key");
    expect(screen.getByLabelText("Credential value")).toBeVisible();
  });

  it("Should keep a stored credential rotate-only on edit", async () => {
    const user = userEvent.setup();
    renderDialog({
      mode: "edit",
      entry: boundSecretProvider,
      initialDraft: providerDraftFromEntry(boundSecretProvider),
    });

    const presence = screen.getByTestId(
      "settings-providers-editor-credential-slot-0-value-presence"
    );
    expect(presence).toHaveTextContent("vault:providers/openrouter/api-key → OPENROUTER_API_KEY");
    expect(screen.queryByLabelText("Credential value")).not.toBeInTheDocument();

    await user.click(
      screen.getByTestId("settings-providers-editor-credential-slot-0-value-replace")
    );
    const input = screen.getByLabelText("Credential value");
    expect(input).toHaveValue("");
    expect(input).toHaveAttribute("type", "password");
  });

  it("Should render the provider name as immutable identity on edit", () => {
    renderDialog({
      mode: "edit",
      entry: nativeProvider,
      initialDraft: providerDraftFromEntry(nativeProvider),
    });

    const identity = screen.getByTestId("settings-providers-editor-identity");
    expect(identity).toHaveTextContent("codex");
    expect(screen.queryByTestId("settings-providers-editor-name-input")).not.toBeInTheDocument();
    expect(screen.getByTestId("provider-detail-title")).toHaveTextContent("Edit Codex");
  });

  it("Should keep runtime fields in Advanced and require a runtime provider only for pi_acp", async () => {
    const user = userEvent.setup();
    renderDialog({ mode: "create" });

    expect(screen.queryByTestId("settings-providers-editor-model-input")).not.toBeInTheDocument();

    await user.click(screen.getByTestId("settings-providers-editor-mode-advanced"));

    expect(screen.getByTestId("settings-providers-editor-model-input")).toBeVisible();
    expect(screen.getByTestId("settings-providers-editor-harness-input")).toBeVisible();
    expect(screen.getByTestId("settings-providers-editor-home-policy-input")).toBeVisible();
    // Advanced appends; the required basics never disappear.
    expect(screen.getByTestId("settings-providers-editor-name-input")).toBeVisible();

    const runtimeProvider = screen.getByTestId("settings-providers-editor-runtime-provider");
    expect(within(runtimeProvider).queryByText("required")).not.toBeInTheDocument();
    const input = within(runtimeProvider).getByRole("textbox");
    expect(input).not.toBeRequired();
    expect(
      within(runtimeProvider).getByRole("button", { name: "About runtime provider" })
    ).toBeEnabled();

    await user.selectOptions(
      screen.getByTestId("settings-providers-editor-harness-input"),
      "pi_acp"
    );

    expect(within(runtimeProvider).getByText("required")).toBeVisible();
    expect(input).toBeRequired();
    expect(input).toHaveAccessibleDescription("Required for pi_acp.");
  });

  it("Should open the edit form from the Configure tab without losing inspect", async () => {
    const user = userEvent.setup();
    renderDialog({ mode: "inspect", entry: nativeProvider });

    expect(screen.getByTestId("provider-detail-title")).toHaveTextContent("Codex");
    expect(screen.queryByTestId("settings-providers-editor-mode-advanced")).not.toBeInTheDocument();
    expect(screen.getByTestId("inspect-auth-mode")).toHaveTextContent("native_cli");

    await user.click(screen.getByTestId("provider-detail-tab-configure"));

    expect(screen.getByTestId("settings-providers-editor-basics")).toBeVisible();
    expect(screen.getByTestId("provider-detail-title")).toHaveTextContent("Edit Codex");

    await user.click(screen.getByTestId("provider-detail-tab-overview"));
    expect(screen.getByTestId("provider-detail-summary")).toBeVisible();
    expect(screen.queryByTestId("settings-providers-editor-basics")).not.toBeInTheDocument();
  });

  it("Should open on a status summary with technical details folded away", async () => {
    const user = userEvent.setup();
    renderDialog({
      mode: "inspect",
      entry: {
        ...nativeProvider,
        session_env_status: [
          {
            name: "GH_TOKEN",
            target_env: "GH_TOKEN",
            secret_ref: "vault:providers/codex/github",
            required: true,
            present: true,
            source: "vault",
          },
          {
            name: "SSH_AUTH_SOCK",
            target_env: "SSH_AUTH_SOCK",
            secret_ref: "env:SSH_AUTH_SOCK",
            required: false,
            present: false,
            source: "env",
          },
        ],
      },
    });

    expect(screen.getByTestId("inspect-login-descriptor-executable")).toHaveTextContent("codex");
    expect(screen.getByTestId("inspect-login-descriptor-action")).toHaveTextContent(
      "Next: Sign in with the provider CLI."
    );
    expect(screen.queryByText("codex login")).not.toBeInTheDocument();

    const summary = screen.getByTestId("provider-detail-summary");
    expect(summary).toBeVisible();
    expect(within(summary).getByTestId("provider-detail-summary-status")).toHaveTextContent(
      "Needs sign-in"
    );
    expect(within(summary).getByTestId("inspect-default-model")).toHaveTextContent("gpt-5.6-sol");
    expect(screen.getByTestId("provider-detail-status")).toHaveTextContent("Needs sign-in");
    expect(screen.getByTestId("inspect-command")).not.toBeVisible();

    await user.click(within(dialog()).getByRole("button", { name: "Technical details" }));
    expect(screen.getByTestId("inspect-command")).toBeVisible();
    expect(screen.getByTestId("inspect-auth-status")).toHaveTextContent("Needs sign-in");
    const token = screen.getByTestId("inspect-credential-GH_TOKEN");
    expect(token).toHaveTextContent("vault:providers/codex/github");
    expect(within(token).getByText("Set")).toBeVisible();
    expect(within(token).queryByRole("textbox")).not.toBeInTheDocument();
    const socket = screen.getByTestId("inspect-credential-SSH_AUTH_SOCK");
    expect(socket).toHaveTextContent("env:SSH_AUTH_SOCK");
    expect(within(socket).getByText("Optional")).toBeVisible();

    await user.click(screen.getByTestId("provider-detail-summary-action"));
    expect(screen.getByTestId("settings-providers-editor-basics")).toBeVisible();
  });

  it("translates only the default sign-in guidance across the summary, details and editor", async () => {
    const user = userEvent.setup();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const view = (locale: "en" | "pt-BR", entry = nativeACPProvider) => (
      <QueryClientProvider client={client}>
        <LocaleProvider locale={locale}>
          <Harness mode="inspect" entry={entry} />
        </LocaleProvider>
      </QueryClientProvider>
    );
    const { rerender } = render(view("en"));
    const summary = screen.getByTestId("provider-detail-summary");
    expect(summary).toHaveTextContent(
      "The provider manages sign-in through its CLI. Check sign-in for the current status."
    );
    rerender(view("pt-BR"));
    const hint = "A CLI do provedor gerencia o login. Verifique o login para ver o status atual.";
    expect(summary).toHaveTextContent(hint);
    await user.click(within(dialog()).getByRole("button", { name: "Detalhes técnicos" }));
    expect(screen.getByTestId("inspect-auth-status")).toHaveTextContent(hint);

    const diagnostic = "CLI status failed: invalid profile";
    rerender(
      view("pt-BR", {
        ...nativeACPProvider,
        auth_status: { ...nativeACPProvider.auth_status!, message: diagnostic },
      })
    );
    expect(summary).toHaveTextContent(diagnostic);
    expect(screen.getByTestId("inspect-auth-status")).toHaveTextContent(diagnostic);
    rerender(
      view("pt-BR", {
        ...nativeACPProvider,
        auth_status: { ...nativeACPProvider.auth_status!, last_probe_at: "2026-04-17T18:10:00Z" },
      })
    );
    expect(summary).toHaveTextContent(nativeACPProvider.auth_status!.message!);
    rerender(view("pt-BR"));
    await user.click(screen.getByTestId("provider-detail-tab-configure"));
    expect(screen.getByTestId("settings-providers-editor-auth-status")).toHaveTextContent(hint);
  });

  it("Should check an unverified sign-in in place without opening the editor", async () => {
    // Invariant: "Check sign-in" runs the live probe; the daemon keeps the verdict for the row.
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = input instanceof Request ? input.url : String(input);
      if (url.includes("/auth/probe")) {
        return Response.json({
          provider: "agy",
          auth_status: { ...nativeACPProvider.auth_status!, state: "authenticated" },
        });
      }
      return Response.json({}, { status: 404 });
    });
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    try {
      renderDialog({ mode: "inspect", entry: nativeACPProvider });
      const action = screen.getByTestId("provider-detail-summary-action");
      expect(action).toHaveTextContent("Check sign-in");

      await user.click(action);

      await vi.waitFor(() => {
        const probe = fetchMock.mock.calls
          .map(([input]) => input)
          .find(input =>
            (input instanceof Request ? input.url : String(input)).includes("/auth/probe")
          );
        expect(probe).toBeInstanceOf(Request);
        expect((probe as Request).method).toBe("POST");
        expect((probe as Request).url).toContain("/api/providers/agy/auth/probe");
      });
      expect(screen.queryByTestId("settings-providers-editor-basics")).not.toBeInTheDocument();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("Should show when a verified sign-in was last checked", () => {
    renderDialog({
      mode: "inspect",
      entry: {
        ...nativeACPProvider,
        auth_status: {
          ...nativeACPProvider.auth_status!,
          state: "authenticated",
          code: undefined,
          message: undefined,
          last_probe_at: new Date(Date.now() - 3 * 60_000).toISOString(),
        },
      },
    });

    expect(screen.getByTestId("provider-detail-summary-status")).toHaveTextContent("Ready");
    expect(screen.getByTestId("provider-detail-checked-at")).toHaveTextContent("Checked");
  });

  it("Should mark Ready with a success dot while the label stays muted", () => {
    const { unmount } = renderDialog({
      mode: "inspect",
      entry: {
        ...nativeACPProvider,
        auth_status: {
          ...nativeACPProvider.auth_status!,
          state: "authenticated",
          code: undefined,
          message: undefined,
        },
      },
    });
    const ready = screen.getByTestId("provider-detail-summary-status");
    expect(ready).toHaveAttribute("data-tone", "success");
    expect(ready).toHaveClass("text-muted-foreground");
    expect(ready.querySelector('[data-slot="pill-dot"]')).toHaveAttribute("data-tone", "success");
    unmount();

    renderDialog({
      mode: "inspect",
      entry: {
        ...nativeACPProvider,
        auth_status: { ...nativeACPProvider.auth_status!, state: "needs_login" },
      },
    });
    expect(screen.getByTestId("provider-detail-summary-status")).toHaveAttribute(
      "data-tone",
      "warning"
    );
  });

  it("Should offer delete only for providers the operator can remove", () => {
    const builtin: SettingsProviderEntry = {
      ...nativeProvider,
      source_metadata: {
        available_targets: ["global-config"],
        effective_source: { kind: "builtin-provider", scope: "user" },
      },
    } as SettingsProviderEntry;
    const { unmount } = renderDialog({ mode: "inspect", entry: builtin });
    expect(screen.queryByTestId("provider-detail-delete")).not.toBeInTheDocument();
    unmount();

    renderDialog({ mode: "inspect", entry: nativeProvider });
    expect(screen.getByTestId("provider-detail-delete")).toHaveTextContent("Delete provider");
  });

  it("Should reopen on the Simple tier after an Advanced edit of another provider", async () => {
    const user = userEvent.setup();
    const { rerender } = renderDialog({
      mode: "edit",
      entry: nativeProvider,
      initialDraft: providerDraftFromEntry(nativeProvider),
    });

    await user.click(screen.getByTestId("settings-providers-editor-mode-advanced"));
    expect(screen.getByTestId("settings-providers-editor-model-input")).toBeVisible();

    // The page keeps this dialog mounted between openings.
    rerender(
      <Harness
        entry={boundSecretProvider}
        initialDraft={providerDraftFromEntry(boundSecretProvider)}
        mode="edit"
      />
    );

    expect(screen.queryByTestId("settings-providers-editor-model-input")).not.toBeInTheDocument();
    expect(screen.getByTestId("settings-providers-editor-basics")).toBeVisible();
  });

  it("Should open the edit form from the inspect footer action", async () => {
    const user = userEvent.setup();
    renderDialog({ mode: "inspect", entry: nativeProvider });

    await user.click(screen.getByTestId("provider-detail-edit"));

    expect(screen.getByTestId("settings-providers-editor-basics")).toBeVisible();
    expect(screen.getByTestId("provider-detail-save")).toHaveTextContent("Save provider");
  });

  it("Should edit the protocol sign-in method without credential controls", async () => {
    const user = userEvent.setup();
    renderDialog({
      mode: "edit",
      entry: nativeACPProvider,
      initialDraft: providerDraftFromEntry(nativeACPProvider),
    });

    const method = screen.getByTestId("settings-providers-editor-auth-acp-method-input");
    expect(method).toBeVisible();
    expect(method).toHaveValue("oauth-personal");
    expect(screen.getByLabelText(/Sign-in method/)).toBe(method);
    expect(method).toHaveAccessibleDescription("Leave empty to use the built-in default.");
    expect(screen.getByRole("button", { name: "About sign-in method" })).toBeEnabled();

    // Native auth mounts no secret, key, ref, or rotation controls.
    expect(
      screen.queryByTestId("settings-providers-editor-credential-slots")
    ).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Credential value")).not.toBeInTheDocument();
    expect(screen.queryByText("Rotate")).not.toBeInTheDocument();

    // Presence is availability truth, not sign-in truth; the protocol source
    // never carries the command-only write-only-config badge.
    const descriptor = screen.getByTestId("settings-providers-editor-auth-login-descriptor");
    expect(
      within(descriptor).getByTestId("settings-providers-editor-auth-login-descriptor-executable")
    ).toHaveTextContent(/^agy$/);
    expect(within(descriptor).queryByText("write-only config")).not.toBeInTheDocument();

    await user.clear(method);
    await user.type(method, "oauth-device");
    expect(method).toHaveValue("oauth-device");
  });

  it("Should badge only the command-owned login source as write-only config", () => {
    renderDialog({
      mode: "edit",
      entry: nativeACPProvider,
      initialDraft: providerDraftFromEntry(nativeACPProvider),
    });
    expect(
      within(screen.getByTestId("settings-providers-editor-auth-login-descriptor")).queryByText(
        "write-only config"
      )
    ).not.toBeInTheDocument();
  });

  it("Should hide the sign-in method when the harness cannot use it", async () => {
    const user = userEvent.setup();
    renderDialog({ mode: "create" });

    expect(screen.getByTestId("settings-providers-editor-auth-acp-method-input")).toBeVisible();

    await user.click(screen.getByTestId("settings-providers-editor-mode-advanced"));
    await user.selectOptions(
      screen.getByTestId("settings-providers-editor-harness-input"),
      "pi_acp"
    );

    expect(
      screen.queryByTestId("settings-providers-editor-auth-acp-method-input")
    ).not.toBeInTheDocument();
  });
});

const managedAdapter: ProviderAdapter = {
  package: "@agentclientprotocol/codex-acp",
  state: "update_available",
  installed_version: "1.2.0",
  previous_version: "1.1.0",
  available_version: "1.3.0",
  baseline_version: "1.0.0",
  auto_update: true,
  held: false,
  last_check_at: "2026-12-20T10:00:00Z",
  can_update: true,
  can_roll_back: true,
};

/** A daemon that serves one provider; each action answers with the adapter that `act` returns. */
function serveAdapter(
  initial: ProviderAdapter | undefined,
  act: (action: string) => ProviderAdapter | string = () => managedAdapter
) {
  let adapter = initial;
  const actions: string[] = [];
  const json = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const request = input as Request;
      const { pathname } = new URL(request.url);
      const action = /^\/api\/providers\/codex\/adapter\/(\w+)$/.exec(pathname)?.[1];
      if (action && request.method === "POST") {
        actions.push(action);
        const result = act(action);
        if (typeof result === "string") return json({ error: result }, 409);
        adapter = result;
        return json({ provider: "codex", adapter });
      }
      if (pathname === "/api/providers/codex") {
        return json({
          name: "codex",
          default: false,
          enabled: true,
          reviewer_mode: "",
          auth_status: nativeProvider.auth_status,
          ...(adapter ? { adapter } : {}),
        });
      }
      return json({ error: "not found", code: "not_found" }, 404);
    })
  );
  return { actions };
}

// Invariant: Overview shows the managed adapter that the daemon reports and offers only the actions
// that the daemon allows; a provider without a managed adapter shows no adapter section.
describe("ProviderDetailDialog managed adapter", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should show the versions and follow an update until the daemon reports the new state", async () => {
    const user = userEvent.setup();
    const lastError = {
      version: "1.3.0",
      message: "the registry did not answer",
      at: "2026-12-20T10:00:00Z",
    };
    const failedAdapter: ProviderAdapter = { ...managedAdapter, last_error: lastError };
    const { actions } = serveAdapter(failedAdapter, () => ({
      ...failedAdapter,
      state: "installing",
      can_update: false,
      can_roll_back: false,
    }));
    renderDialog({ mode: "inspect", entry: nativeProvider });

    const section = await screen.findByTestId("provider-detail-adapter");
    expect(within(section).getByTestId("provider-detail-adapter-state")).toHaveTextContent(
      "Update available"
    );
    expect(section).toHaveTextContent("1.2.0");
    expect(section).toHaveTextContent("1.3.0");
    expect(within(section).getByRole("alert")).toHaveTextContent("the registry did not answer");

    await user.click(within(section).getByRole("button", { name: "Update to 1.3.0" }));

    await waitFor(() =>
      expect(screen.getByTestId("provider-detail-adapter-state")).toHaveTextContent("Installing")
    );
    expect(actions).toEqual(["update"]);
    expect(within(screen.getByTestId("provider-detail-adapter")).queryByRole("alert")).toBeNull();
    expect(screen.queryByTestId("provider-detail-adapter-update")).toBeNull();
    expect(screen.queryByTestId("provider-detail-adapter-rollback")).toBeNull();
    expect(screen.getByRole("button", { name: "Check for updates" })).toBeDisabled();
  });

  it("Should roll back to the previous version and explain the hold", async () => {
    const user = userEvent.setup();
    const { actions } = serveAdapter(managedAdapter, () => ({
      ...managedAdapter,
      installed_version: "1.1.0",
      previous_version: undefined,
      held: true,
      can_roll_back: false,
    }));
    renderDialog({ mode: "inspect", entry: nativeProvider });

    await user.click(await screen.findByRole("button", { name: "Roll back to 1.1.0" }));

    expect(await screen.findByText(/^You rolled back this adapter\./)).toBeVisible();
    expect(actions).toEqual(["rollback"]);
    expect(screen.queryByTestId("provider-detail-adapter-rollback")).toBeNull();
  });

  it("Should show why an action failed and keep the installed version", async () => {
    const user = userEvent.setup();
    serveAdapter(managedAdapter, () => "another adapter operation is in progress");
    renderDialog({ mode: "inspect", entry: nativeProvider });

    await user.click(await screen.findByRole("button", { name: "Check for updates" }));

    const section = screen.getByTestId("provider-detail-adapter");
    expect(await within(section).findByRole("alert")).toHaveTextContent(
      "another adapter operation is in progress"
    );
    expect(section).toHaveTextContent("1.2.0");
  });

  it("Should show no adapter section when the provider has no managed adapter", async () => {
    serveAdapter(undefined);
    renderDialog({ mode: "inspect", entry: nativeProvider });

    await waitFor(() =>
      expect(
        vi
          .mocked(globalThis.fetch)
          .mock.calls.some(([input]) => (input as Request).url.endsWith("/api/providers/codex"))
      ).toBe(true)
    );
    expect(screen.queryByTestId("provider-detail-adapter")).toBeNull();
  });
});
