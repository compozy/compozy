import type { SettingsProviderEntry } from "@/systems/settings/types";

export const vertexGeminiFixture: SettingsProviderEntry = {
  name: "gemini-vertex",
  default: false,
  command_available: true,
  settings: {
    enabled: true,
    command: "gemini --acp",
    display_name: "Gemini on Vertex AI",
    harness: "acp",
    runtime_provider: "gemini",
    auth_mode: "bound_secret",
    vertex: { enabled: true, auth: "api_key", api_key_ref: "env:GOOGLE_API_KEY" },
  },
  source_metadata: {
    available_targets: ["global-config"],
    effective_source: { kind: "global-config", scope: "user" },
  },
};

export const vertexAdcFixture: SettingsProviderEntry = {
  ...vertexGeminiFixture,
  settings: {
    ...vertexGeminiFixture.settings,
    auth_mode: "native_cli",
    vertex: { enabled: true, auth: "adc", project: "demo-project", location: "global" },
  },
};

export const vertexUnsupportedFixture: SettingsProviderEntry = {
  ...vertexAdcFixture,
  name: "codex",
  settings: {
    ...vertexAdcFixture.settings,
    display_name: "Codex",
    runtime_provider: "codex",
    command: "codex-acp",
  },
};
