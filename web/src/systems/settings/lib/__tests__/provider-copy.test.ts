import { describe, expect, it } from "vitest";

import { settingsProviderFixtures } from "../../mocks/fixtures";
import { providerAuthSummary, providerStatusCopy } from "../provider-copy";
import type { ProviderStateView } from "../provider-state";

const claudeProvider = settingsProviderFixtures[0]!;
const envProvider = settingsProviderFixtures[2]!;

describe("providerStatusCopy", () => {
  const installed: ProviderStateView = {
    label: "installed",
    display: "Ready",
    tone: "success",
    hint: null,
    cta: { label: "Edit settings", intent: "edit" },
  };

  it.each([
    ["en", 1, "Ready · 1 model"],
    ["en", 2, "Ready · 2 models"],
    ["pt-BR", 1, "Disponível · 1 modelo"],
    ["pt-BR", 2, "Disponível · 2 modelos"],
  ] as const)("counts in %s %d models", (locale, count, label) => {
    expect(providerStatusCopy(installed, count, locale).label).toBe(label);
  });
});

describe("providerAuthSummary", () => {
  it("names an environment-backed bound secret without claiming Vault storage", () => {
    expect(providerAuthSummary(envProvider)).toBe("Uses OPENROUTER_API_KEY from the environment");
  });

  it("names Vault only for a vault secret reference", () => {
    expect(
      providerAuthSummary({
        ...envProvider,
        credentials: envProvider.credentials?.map(credential => ({
          ...credential,
          secret_ref: "vault:openrouter/api-key",
        })),
      })
    ).toBe("Key stored in Vault");
  });

  it("surfaces unknown native login state", () => {
    expect(providerAuthSummary(claudeProvider)).toBe("Local sign-in not verified");
  });

  it("names Google Vertex AI ADC when Vertex is enabled with ADC", () => {
    expect(
      providerAuthSummary({
        ...claudeProvider,
        settings: {
          ...claudeProvider.settings,
          vertex: {
            enabled: true,
            auth: "adc",
            project: "acme-vertex-prod",
            location: "us-east5",
          },
        },
        auth_status: {
          ...claudeProvider.auth_status!,
          state: "needs_login",
        },
      })
    ).toBe("Google Vertex AI (ADC)");
  });

  it.each([
    ["en", "Google Vertex AI (Express Mode API key)"],
    ["pt-BR", "Google Vertex AI (chave de API do Express Mode)"],
  ] as const)("names the Vertex Express Mode API key in %s", (locale, expected) => {
    expect(
      providerAuthSummary(
        {
          ...claudeProvider,
          name: "gemini",
          settings: {
            ...claudeProvider.settings,
            vertex: {
              enabled: true,
              auth: "api_key",
              api_key_ref: "vault:providers/gemini/api-key",
            },
          },
        },
        locale
      )
    ).toBe(expected);
  });

  it("falls back to normal CLI auth summary when Vertex is explicitly disabled", () => {
    expect(
      providerAuthSummary({
        ...claudeProvider,
        settings: {
          ...claudeProvider.settings,
          vertex: {
            enabled: false,
            auth: "adc",
            project: "acme-vertex-prod",
            location: "us-east5",
          },
        },
        auth_status: {
          ...claudeProvider.auth_status!,
          state: "needs_login",
        },
      })
    ).toBe("Sign in with the local CLI");
  });
});
