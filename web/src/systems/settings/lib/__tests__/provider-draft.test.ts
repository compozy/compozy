import { describe, expect, it } from "vitest";

import type { SettingsProviderEntry } from "../../types";
import {
  emptyProviderDraft,
  removeProviderCredentialSlot,
  providerDraftFromEntry,
  providerDraftIsValid,
  providerDraftToRequest,
  updateProviderVertexField,
  withProviderAuthMode,
  withProviderVertexAuth,
  withProviderVertexEnabled,
} from "../provider-draft";
import { providerVertexFamily, validateProviderVertexDraft } from "../provider-vertex";

function nativeACPEntry(
  overrides: Partial<SettingsProviderEntry["settings"]> = {}
): SettingsProviderEntry {
  return {
    name: "agy",
    default: false,
    command_available: true,
    settings: {
      enabled: true,
      command: "agy acp",
      display_name: "Google Antigravity",
      harness: "acp",
      auth_mode: "native_cli",
      env_policy: "filtered",
      home_policy: "operator",
      auth_acp_method: "oauth-personal",
      ...overrides,
    },
    auth_status: {
      mode: "native_cli",
      env_policy: "filtered",
      home_policy: "operator",
      state: "unknown",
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
}

// UT-025 (web half): the switch owns `enabled`; a full-edit save never carries it, so a dialog
// opened before a toggle cannot turn the provider back on (or off).
describe("providerDraftToRequest enabled", () => {
  it.each([true, false])(
    "never sends enabled for a provider with enabled = %s (UT-025)",
    enabled => {
      const draft = providerDraftFromEntry(nativeACPEntry({ enabled }));
      const request = providerDraftToRequest({ ...draft, display_name: "Renamed" }, "");
      expect("enabled" in (request.settings ?? {})).toBe(false);
      expect(JSON.stringify(request)).not.toContain("enabled");
    }
  );
});

describe("providerDraft ACP sign-in method", () => {
  it("loads the protocol method from the entry", () => {
    expect(providerDraftFromEntry(nativeACPEntry()).auth_acp_method).toBe("oauth-personal");
  });

  it("preserves the method when an unrelated field is edited", () => {
    const draft = {
      ...providerDraftFromEntry(nativeACPEntry()),
      display_name: "Renamed",
    };
    expect(providerDraftToRequest(draft, "oauth-personal").settings?.auth_acp_method).toBe(
      "oauth-personal"
    );
  });

  it("submits a present-empty removal when the stored method is cleared", () => {
    const draft = { ...providerDraftFromEntry(nativeACPEntry()), auth_acp_method: "  " };
    const settings = providerDraftToRequest(draft, "oauth-personal").settings ?? {};
    expect("auth_acp_method" in settings).toBe(true);
    expect(settings.auth_acp_method).toBe("");
  });

  it("omits the method when it was never stored", () => {
    const draft = providerDraftFromEntry(nativeACPEntry({ auth_acp_method: undefined }));
    draft.auth_acp_method = "";
    expect("auth_acp_method" in (providerDraftToRequest(draft, "").settings ?? {})).toBe(false);
  });

  it("never submits a method for an inapplicable harness or auth mode", () => {
    const harnessDraft = {
      ...providerDraftFromEntry(nativeACPEntry()),
      harness: "pi_acp",
    };
    expect("auth_acp_method" in (providerDraftToRequest(harnessDraft, "").settings ?? {})).toBe(
      false
    );

    const modeDraft = withProviderAuthMode(providerDraftFromEntry(nativeACPEntry()), "none");
    expect(modeDraft.auth_acp_method).toBe("");
    expect("auth_acp_method" in (providerDraftToRequest(modeDraft, "").settings ?? {})).toBe(false);
  });

  it("removes a stored override when the draft becomes inapplicable", () => {
    const draft = {
      ...providerDraftFromEntry(nativeACPEntry()),
      harness: "pi_acp",
    };
    expect(providerDraftToRequest(draft, "oauth-personal").settings?.auth_acp_method).toBe("");
  });

  it("drops the method when auth ownership leaves native_cli", () => {
    const draft = providerDraftFromEntry(nativeACPEntry());
    expect(withProviderAuthMode(draft, "bound_secret").auth_acp_method).toBe("");
    expect(withProviderAuthMode(draft, "none").auth_acp_method).toBe("");
  });

  it("starts a create draft without a method", () => {
    expect(emptyProviderDraft().auth_acp_method).toBe("");
  });
});

describe("providerDraft command authorship", () => {
  it("omits an untouched inherited command from the request", () => {
    const draft = providerDraftFromEntry(nativeACPEntry({ command_inherited: true }));
    expect(draft.command_inherited).toBe(true);
    expect(providerDraftToRequest(draft).settings).not.toHaveProperty("command");
  });

  it("submits typed text when the operator edits an inherited command", () => {
    const draft = {
      ...providerDraftFromEntry(nativeACPEntry({ command_inherited: true })),
      command: "npx -y opencode-ai@latest acp",
      command_dirty: true,
    };
    expect(providerDraftToRequest(draft).settings?.command).toBe("npx -y opencode-ai@latest acp");
  });

  it("keeps an untouched authored command through an unrelated save", () => {
    const draft = { ...providerDraftFromEntry(nativeACPEntry()), display_name: "Renamed" };
    expect(providerDraftToRequest(draft).settings?.command).toBe("agy acp");
  });

  it("omits a cleared authored command so the daemon returns to the default", () => {
    const draft = {
      ...providerDraftFromEntry(nativeACPEntry()),
      command: "",
      command_dirty: true,
    };
    expect(providerDraftToRequest(draft).settings).not.toHaveProperty("command");
  });
});

function vertexProviderEntry(
  name: string,
  settingsOverrides: Partial<SettingsProviderEntry["settings"]> = {}
): SettingsProviderEntry {
  return {
    ...nativeACPEntry({
      command: `${name} acp`,
      display_name: name,
      auth_acp_method: undefined,
      ...settingsOverrides,
    }),
    name,
  };
}

describe("providerDraft Google Vertex AI", () => {
  it("loads Vertex ADC settings and omits vertex when untouched on save", () => {
    const entry = vertexProviderEntry("claude", {
      vertex: {
        enabled: true,
        auth: "adc",
        project: "acme-vertex-prod",
        location: "us-east5",
        credentials_file_ref: "env:GOOGLE_APPLICATION_CREDENTIALS",
      },
    });
    const draft = providerDraftFromEntry(entry);

    expect(draft.vertex_enabled).toBe(true);
    expect(draft.vertex_auth).toBe("adc");
    expect(draft.vertex_project).toBe("acme-vertex-prod");
    expect(draft.vertex_location).toBe("us-east5");
    expect(draft.vertex_credentials_file_ref).toBe("env:GOOGLE_APPLICATION_CREDENTIALS");
    expect(draft.vertex_dirty).toBe(false);

    const request = providerDraftToRequest({ ...draft, display_name: "Claude Vertex" });
    expect("vertex" in (request.settings ?? {})).toBe(false);
  });

  it("loads Vertex Express Mode settings and infers implicit enabled/auth", () => {
    const entry = vertexProviderEntry("gemini", {
      vertex: {
        api_key_ref: "vault:providers/gemini/vertex_api_key",
      },
    });
    const draft = providerDraftFromEntry(entry);

    expect(draft.vertex_enabled).toBe(true);
    expect(draft.vertex_auth).toBe("api_key");
    expect(draft.vertex_api_key_ref).toBe("vault:providers/gemini/vertex_api_key");
    expect(draft.vertex_dirty).toBe(false);
  });

  it("submits enabled: false while preserving saved fields when Vertex is toggled off", () => {
    const entry = vertexProviderEntry("claude", {
      auth_mode: "bound_secret",
      vertex: {
        enabled: true,
        auth: "adc",
        project: "acme-vertex-prod",
        location: "us-east5",
        credentials_file_ref: "vault:providers/claude/vertex_credentials_file",
      },
    });
    const disabled = withProviderVertexEnabled(providerDraftFromEntry(entry), false);
    const request = providerDraftToRequest(disabled);

    expect(request.settings?.auth_mode).toBe("native_cli");
    expect(request.settings?.vertex).toEqual({
      enabled: false,
      auth: "adc",
      project: "acme-vertex-prod",
      location: "us-east5",
      credentials_file_ref: "vault:providers/claude/vertex_credentials_file",
    });
  });

  it("infers Vertex-only credential ownership and returns to local ADC after removing the last additional slot", () => {
    const entry = vertexProviderEntry("gemini", {
      auth_mode: "bound_secret",
      vertex: { project: "example", location: "global" },
      credential_slots: [{ name: "aux", target_env: "AUX", secret_ref: "env:AUX", required: true }],
    });
    const draft = removeProviderCredentialSlot(providerDraftFromEntry(entry), 0);
    expect(draft.auth_mode).toBe("native_cli");
    expect(providerDraftIsValid(draft, { mode: "edit", existingNames: [] })).toBe(true);
    expect(providerDraftToRequest(draft).settings).not.toHaveProperty("auth_mode");
    const bound = updateProviderVertexField(draft, "vertex_credentials_file_ref", "env:ADC");
    expect(bound.auth_mode).toBe("bound_secret");
    expect(providerDraftToRequest(bound).settings).not.toHaveProperty("auth_mode");
  });

  it("sends only the active auth mode ref when switching Gemini from ADC to Express Mode", () => {
    const entry = vertexProviderEntry("gemini", {
      vertex: {
        enabled: true,
        auth: "adc",
        project: "acme-vertex-prod",
        location: "global",
        credentials_file_ref: "env:GOOGLE_APPLICATION_CREDENTIALS",
      },
    });
    let draft = providerDraftFromEntry(entry);
    draft = withProviderVertexAuth(draft, "api_key");
    draft = updateProviderVertexField(
      draft,
      "vertex_api_key_ref",
      "vault:providers/gemini/api-key"
    );

    expect(providerDraftIsValid(draft, { mode: "edit", existingNames: ["gemini"] })).toBe(true);
    expect(providerDraftToRequest(draft).settings?.vertex).toEqual({
      enabled: true,
      auth: "api_key",
      project: "acme-vertex-prod",
      location: "global",
      api_key_ref: "vault:providers/gemini/api-key",
    });
  });

  it("validates ADC required fields, identifiers, and optional credentials_file_ref", () => {
    let draft = withProviderVertexEnabled(
      providerDraftFromEntry(vertexProviderEntry("claude")),
      true
    );
    expect(providerDraftIsValid(draft, { mode: "edit", existingNames: ["claude"] })).toBe(false);
    expect(validateProviderVertexDraft(draft)).toMatchObject({
      project: expect.stringMatching(/required/i),
      location: expect.stringMatching(/required/i),
    });

    draft = updateProviderVertexField(draft, "vertex_project", "bad project");
    draft = updateProviderVertexField(draft, "vertex_location", "us-east5");
    expect(providerDraftIsValid(draft, { mode: "edit", existingNames: ["claude"] })).toBe(false);
    expect(validateProviderVertexDraft(draft).project).toMatch(/spaces/i);

    draft = updateProviderVertexField(draft, "vertex_project", "acme-vertex-prod");
    expect(providerDraftIsValid(draft, { mode: "edit", existingNames: ["claude"] })).toBe(true);

    draft = updateProviderVertexField(
      draft,
      "vertex_credentials_file_ref",
      "/tmp/service-account.json"
    );
    expect(providerDraftIsValid(draft, { mode: "edit", existingNames: ["claude"] })).toBe(false);

    draft = updateProviderVertexField(
      draft,
      "vertex_credentials_file_ref",
      "env:GOOGLE_APPLICATION_CREDENTIALS"
    );
    expect(providerDraftIsValid(draft, { mode: "edit", existingNames: ["claude"] })).toBe(true);
  });

  it.each([
    ["HTTPS://models.example.com/v1/@team", true],
    ["https://@models.example.com/list", false],
    ["https://user:pass@models.example.com/list", false],
    ["https://models.example.com/list?key=private", false],
    ["https:///models.example.com/list", false],
    ["https://models.example.com/\u0001list", false],
    ["https://models.example.com/\u007flist", false],
  ] as const)("checks Express destination %s", (endpoint, accepted) => {
    const draft = withProviderVertexAuth(
      withProviderVertexEnabled(providerDraftFromEntry(vertexProviderEntry("gemini")), true),
      "api_key"
    );
    const edited = updateProviderVertexField(
      updateProviderVertexField(draft, "vertex_api_key_ref", "env:GOOGLE_API_KEY"),
      "vertex_express_discovery_endpoint",
      endpoint
    );
    expect(providerDraftIsValid(edited, { mode: "edit", existingNames: ["gemini"] })).toBe(
      accepted
    );
  });

  it("validates Gemini Express Mode api_key_ref with optional project and location", () => {
    let draft = withProviderVertexEnabled(
      providerDraftFromEntry(vertexProviderEntry("gemini")),
      true
    );
    draft = withProviderVertexAuth(draft, "api_key");
    expect(providerDraftIsValid(draft, { mode: "edit", existingNames: ["gemini"] })).toBe(false);

    draft = updateProviderVertexField(draft, "vertex_api_key_ref", "AIza-plaintext-key");
    expect(providerDraftIsValid(draft, { mode: "edit", existingNames: ["gemini"] })).toBe(false);

    draft = updateProviderVertexField(draft, "vertex_api_key_ref", "vault:other/gemini/api-key");
    expect(providerDraftIsValid(draft, { mode: "edit", existingNames: ["gemini"] })).toBe(false);

    draft = updateProviderVertexField(draft, "vertex_api_key_ref", "vault:providers/gemini");
    expect(providerDraftIsValid(draft, { mode: "edit", existingNames: ["gemini"] })).toBe(false);

    draft = updateProviderVertexField(draft, "vertex_api_key_ref", "env:GOOGLE_API_KEY");
    expect(providerDraftIsValid(draft, { mode: "edit", existingNames: ["gemini"] })).toBe(true);

    draft = updateProviderVertexField(
      draft,
      "vertex_api_key_ref",
      "vault:providers/gemini/api-key"
    );
    expect(providerDraftIsValid(draft, { mode: "edit", existingNames: ["gemini"] })).toBe(true);
  });

  it("rejects Express Mode api_key on Claude and supports custom Claude/Gemini ACP overlays", () => {
    const claudeApiKey = {
      ...withProviderVertexEnabled(providerDraftFromEntry(vertexProviderEntry("claude")), true),
      vertex_auth: "api_key" as const,
      vertex_api_key_ref: "env:GOOGLE_API_KEY",
    };
    expect(providerDraftIsValid(claudeApiKey, { mode: "edit", existingNames: ["claude"] })).toBe(
      false
    );
    expect(validateProviderVertexDraft(claudeApiKey).auth).toMatch(/Claude.*ADC/i);

    const customOverlay = {
      ...emptyProviderDraft(),
      name: "claude-enterprise",
      command: "claude-acp",
      harness: "acp",
      runtime_provider: "claude",
      vertex_enabled: true,
      vertex_auth: "adc" as const,
      vertex_project: "acme-prod",
      vertex_location: "us-east5",
      vertex_dirty: true,
    };
    expect(providerVertexFamily(customOverlay)).toBe("claude");
    expect(providerDraftIsValid(customOverlay, { mode: "create", existingNames: [] })).toBe(true);

    const piOverlay = { ...customOverlay, harness: "pi_acp" };
    expect(providerVertexFamily(piOverlay)).toBeNull();
    expect(providerDraftIsValid(piOverlay, { mode: "create", existingNames: [] })).toBe(false);
  });
});
