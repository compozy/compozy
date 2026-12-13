import type { SettingsProviderEntry } from "../types";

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
