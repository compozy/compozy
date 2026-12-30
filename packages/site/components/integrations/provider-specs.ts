import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_integrations";
import {
  BUILTIN_PROVIDER_COUNT,
  BUILTIN_PROVIDER_INTEGRATIONS,
} from "@/components/landing/provider-data";

export type BuiltinProviderId = (typeof BUILTIN_PROVIDER_INTEGRATIONS)[number]["id"];

export const INTEGRATION_SLUGS = [
  "claude-code",
  "codex",
  "cursor",
  "github-copilot-cli",
  "gemini-cli",
  "opencode",
  "antigravity",
] as const;

export type IntegrationSlug = (typeof INTEGRATION_SLUGS)[number];

type AuthKind = "native_cli" | "protocol_login" | "pi_login" | "bound_secret";

export interface ProviderSpec {
  readonly id: BuiltinProviderId;
  readonly slug: IntegrationSlug | null;
  readonly harness: "acp" | "pi_acp";
  readonly command: string;
  readonly defaultModel: string | null;
  readonly authKind: AuthKind;
  readonly secretEnv: string | null;
}

export interface ProviderRow {
  readonly id: BuiltinProviderId;
  readonly name: string;
  readonly slug: IntegrationSlug | null;
  readonly harness: "acp" | "pi_acp";
  readonly command: string;
  readonly defaultModel: string;
  readonly authLabel: string;
  readonly usesVault: boolean;
}

const PROVIDER_NAME_BY_ID = new Map<BuiltinProviderId, string>(
  BUILTIN_PROVIDER_INTEGRATIONS.map(item => [item.id, item.name])
);

const PROVIDER_SPECS: readonly ProviderSpec[] = [
  {
    id: "claude",
    slug: "claude-code",
    harness: "acp",
    command: "npx -y @agentclientprotocol/claude-agent-acp@latest",
    defaultModel: "claude-sonnet-5",
    authKind: "native_cli",
    secretEnv: null,
  },
  {
    id: "codex",
    slug: "codex",
    harness: "acp",
    command: "npx -y @agentclientprotocol/codex-acp@latest",
    defaultModel: "gpt-5.6-sol",
    authKind: "native_cli",
    secretEnv: null,
  },
  {
    id: "cursor",
    slug: "cursor",
    harness: "acp",
    command: "cursor-agent acp",
    defaultModel: null,
    authKind: "native_cli",
    secretEnv: null,
  },
  {
    id: "copilot",
    slug: "github-copilot-cli",
    harness: "acp",
    command: "copilot --acp --stdio",
    defaultModel: null,
    authKind: "native_cli",
    secretEnv: null,
  },
  {
    id: "gemini",
    slug: "gemini-cli",
    harness: "acp",
    command: "gemini --acp",
    defaultModel: "gemini-3.1-pro-preview",
    authKind: "native_cli",
    secretEnv: null,
  },
  {
    id: "opencode",
    slug: "opencode",
    harness: "acp",
    command: "opencode acp",
    defaultModel: null,
    authKind: "native_cli",
    secretEnv: null,
  },
  {
    id: "agy",
    slug: "antigravity",
    harness: "acp",
    command: "agy acp",
    defaultModel: null,
    authKind: "protocol_login",
    secretEnv: null,
  },
  {
    id: "pi",
    slug: null,
    harness: "pi_acp",
    command: "npx -y pi-acp@latest",
    defaultModel: "claude-opus-4-7",
    authKind: "pi_login",
    secretEnv: null,
  },
  {
    id: "kimi-cli",
    slug: null,
    harness: "acp",
    command: "kimi acp",
    defaultModel: null,
    authKind: "native_cli",
    secretEnv: null,
  },
  {
    id: "qwen-code",
    slug: null,
    harness: "acp",
    command: "npx -y @qwen-code/qwen-code@latest --acp --experimental-skills",
    defaultModel: "qwen3.6-plus",
    authKind: "native_cli",
    secretEnv: null,
  },
  {
    id: "openrouter",
    slug: null,
    harness: "pi_acp",
    command: "npx -y pi-acp@latest",
    defaultModel: "openai/gpt-5.4",
    authKind: "bound_secret",
    secretEnv: "OPENROUTER_API_KEY",
  },
  {
    id: "zai",
    slug: null,
    harness: "pi_acp",
    command: "npx -y pi-acp@latest",
    defaultModel: "glm-4.6",
    authKind: "bound_secret",
    secretEnv: "ZAI_API_KEY",
  },
  {
    id: "moonshot",
    slug: null,
    harness: "pi_acp",
    command: "npx -y pi-acp@latest",
    defaultModel: "kimi-k2-thinking",
    authKind: "bound_secret",
    secretEnv: "KIMI_API_KEY",
  },
  {
    id: "vercel-ai-gateway",
    slug: null,
    harness: "pi_acp",
    command: "npx -y pi-acp@latest",
    defaultModel: "anthropic/claude-opus-4-7",
    authKind: "bound_secret",
    secretEnv: "AI_GATEWAY_API_KEY",
  },
  {
    id: "xai",
    slug: null,
    harness: "pi_acp",
    command: "npx -y pi-acp@latest",
    defaultModel: "grok-4-fast-non-reasoning",
    authKind: "bound_secret",
    secretEnv: "XAI_API_KEY",
  },
];

const SPEC_BY_SLUG = new Map<IntegrationSlug, ProviderSpec>(
  PROVIDER_SPECS.flatMap(spec => (spec.slug ? [[spec.slug, spec]] : []))
);

export const CUSTOM_PROVIDER_SNIPPET = `[providers.team-agent]
display_name = "Team Agent"
command = "team-agent acp"`;

export function isIntegrationSlug(value: string): value is IntegrationSlug {
  return SPEC_BY_SLUG.has(value as IntegrationSlug);
}

export function providerSpecForSlug(slug: IntegrationSlug): ProviderSpec {
  const spec = SPEC_BY_SLUG.get(slug);
  if (!spec) throw new Error(`Unknown integration slug: ${slug}`);
  return spec;
}

export function providerDisplayName(id: BuiltinProviderId): string {
  return PROVIDER_NAME_BY_ID.get(id) ?? id;
}

export function authLabelFor(spec: ProviderSpec, locale: Locale): string {
  switch (spec.authKind) {
    case "protocol_login":
      return m.site_integrations_auth_protocol({}, { locale });
    case "pi_login":
      return m.site_integrations_auth_pi({}, { locale });
    case "bound_secret":
      return m.site_integrations_auth_secret({ env: spec.secretEnv ?? "" }, { locale });
    default:
      return m.site_integrations_auth_native({}, { locale });
  }
}

export function defaultModelFor(spec: ProviderSpec, locale: Locale): string {
  return spec.defaultModel ?? m.site_integrations_model_advertised({}, { locale });
}

export function allProviderRows(locale: Locale): readonly ProviderRow[] {
  return PROVIDER_SPECS.map(spec => ({
    id: spec.id,
    name: providerDisplayName(spec.id),
    slug: spec.slug,
    harness: spec.harness,
    command: spec.command,
    defaultModel: defaultModelFor(spec, locale),
    authLabel: authLabelFor(spec, locale),
    usesVault: spec.authKind === "bound_secret",
  }));
}

export { BUILTIN_PROVIDER_COUNT };
