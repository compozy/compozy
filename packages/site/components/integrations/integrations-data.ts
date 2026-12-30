import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_integrations";
import {
  INTEGRATION_SLUGS,
  authLabelFor,
  defaultModelFor,
  providerDisplayName,
  providerSpecForSlug,
  type BuiltinProviderId,
  type IntegrationSlug,
} from "./provider-specs";

export interface ProviderHighlight {
  readonly id: string;
  readonly heading: string;
  readonly body: string;
}

export interface ProviderGuide {
  readonly slug: IntegrationSlug;
  readonly providerId: BuiltinProviderId;
  readonly name: string;
  readonly metaTitle: string;
  readonly metaDescription: string;
  readonly lead: string;
  readonly harness: "acp" | "pi_acp";
  readonly command: string;
  readonly defaultModel: string;
  readonly authLabel: string;
  readonly agentMd: string;
  readonly configToml: string;
  readonly cliCommands: string;
  readonly highlights: readonly ProviderHighlight[];
  readonly notes: readonly { readonly id: string; readonly text: string }[];
  readonly relatedSlugs: readonly IntegrationSlug[];
}

export function providerGuideSummary(
  slug: IntegrationSlug,
  locale: Locale
): {
  readonly slug: IntegrationSlug;
  readonly providerId: BuiltinProviderId;
  readonly name: string;
  readonly command: string;
  readonly authLabel: string;
  readonly lead: string;
} {
  const guide = providerGuide(slug, locale);
  return {
    slug: guide.slug,
    providerId: guide.providerId,
    name: guide.name,
    command: guide.command,
    authLabel: guide.authLabel,
    lead: guide.lead,
  };
}

export function featuredProviderSummaries(locale: Locale) {
  return INTEGRATION_SLUGS.map(slug => providerGuideSummary(slug, locale));
}

export function providerGuide(slug: IntegrationSlug, locale: Locale): ProviderGuide {
  const spec = providerSpecForSlug(slug);
  const name = providerDisplayName(spec.id);
  const base = {
    slug,
    providerId: spec.id,
    name,
    metaTitle: m.site_integrations_detail_meta_title({ name }, { locale }),
    harness: spec.harness,
    command: spec.command,
    defaultModel: defaultModelFor(spec, locale),
    authLabel: authLabelFor(spec, locale),
  };

  switch (slug) {
    case "claude-code":
      return {
        ...base,
        metaDescription: m.site_integrations_claude_meta({}, { locale }),
        lead: m.site_integrations_claude_lead({}, { locale }),
        agentMd: `---\nname: claude-worker\nprovider: claude\nmodel: claude-sonnet-5\nlean_environment: true\n---\nImplement scoped repository changes and verify tests before completion.`,
        configToml: `[defaults]\nprovider = "claude"\n\n[providers.claude.models]\ndefault = "claude-sonnet-5"`,
        cliCommands: `compozy provider auth login claude\ncompozy provider inspect claude -o json\ncompozy session new --workspace . --agent claude-worker --name feature-slice`,
        highlights: [
          {
            id: "adapter",
            heading: m.site_integrations_claude_h1_title({}, { locale }),
            body: m.site_integrations_claude_h1_body({}, { locale }),
          },
          {
            id: "login",
            heading: m.site_integrations_claude_h2_title({}, { locale }),
            body: m.site_integrations_claude_h2_body({}, { locale }),
          },
          {
            id: "http-tools",
            heading: m.site_integrations_claude_h3_title({}, { locale }),
            body: m.site_integrations_claude_h3_body({}, { locale }),
          },
          {
            id: "lean-env",
            heading: m.site_integrations_claude_h4_title({}, { locale }),
            body: m.site_integrations_claude_h4_body({}, { locale }),
          },
        ],
        notes: [
          { id: "n1", text: m.site_integrations_claude_n1({}, { locale }) },
          { id: "n2", text: m.site_integrations_claude_n2({}, { locale }) },
          { id: "n3", text: m.site_integrations_claude_n3({}, { locale }) },
        ],
        relatedSlugs: ["codex", "cursor", "github-copilot-cli"],
      };
    case "codex":
      return {
        ...base,
        metaDescription: m.site_integrations_codex_meta({}, { locale }),
        lead: m.site_integrations_codex_lead({}, { locale }),
        agentMd: `---\nname: codex-builder\nprovider: codex\nmodel: gpt-5.6-sol\n---\nImplement requested changes on an isolated worktree and report exact verification steps.`,
        configToml: `[providers.codex.session_env]\nGH_TOKEN = "vault:providers/codex/github"\nSSH_AUTH_SOCK = { ref = "env:SSH_AUTH_SOCK", required = false }`,
        cliCommands: `compozy provider auth login codex\ncompozy provider adapter status codex\ncompozy session new --workspace . --agent codex-builder --new-worktree`,
        highlights: [
          {
            id: "adapter",
            heading: m.site_integrations_codex_h1_title({}, { locale }),
            body: m.site_integrations_codex_h1_body({}, { locale }),
          },
          {
            id: "session-env",
            heading: m.site_integrations_codex_h2_title({}, { locale }),
            body: m.site_integrations_codex_h2_body(
              { configPath: "providers.codex.session_env" },
              { locale }
            ),
          },
          {
            id: "wrapper",
            heading: m.site_integrations_codex_h3_title({}, { locale }),
            body: m.site_integrations_codex_h3_body({}, { locale }),
          },
          {
            id: "http-tools",
            heading: m.site_integrations_codex_h4_title({}, { locale }),
            body: m.site_integrations_codex_h4_body({}, { locale }),
          },
        ],
        notes: [
          { id: "n1", text: m.site_integrations_codex_n1({}, { locale }) },
          {
            id: "n2",
            text: m.site_integrations_codex_n2(
              { nativeCmd: "codex login", compozyCmd: "compozy provider auth login codex" },
              { locale }
            ),
          },
          { id: "n3", text: m.site_integrations_codex_n3({}, { locale }) },
        ],
        relatedSlugs: ["claude-code", "cursor", "opencode"],
      };
    case "cursor":
      return {
        ...base,
        metaDescription: m.site_integrations_cursor_meta({}, { locale }),
        lead: m.site_integrations_cursor_lead({}, { locale }),
        agentMd: `---\nname: cursor-reviewer\nprovider: cursor\n---\nInspect the active branch diff and list concrete findings with file paths.`,
        configToml: `[defaults]\nprovider = "cursor"\n\n[providers.cursor]\ncommand = "cursor-agent acp"`,
        cliCommands: `compozy provider inspect cursor -o json\ncompozy provider models --provider cursor\ncompozy session new --workspace . --agent cursor-reviewer --name diff-review`,
        highlights: [
          {
            id: "discovery",
            heading: m.site_integrations_cursor_h1_title({}, { locale }),
            body: m.site_integrations_cursor_h1_body({}, { locale }),
          },
          {
            id: "auth",
            heading: m.site_integrations_cursor_h2_title({}, { locale }),
            body: m.site_integrations_cursor_h2_body({}, { locale }),
          },
          {
            id: "continuation",
            heading: m.site_integrations_cursor_h3_title({}, { locale }),
            body: m.site_integrations_cursor_h3_body({}, { locale }),
          },
          {
            id: "worktrees",
            heading: m.site_integrations_cursor_h4_title({}, { locale }),
            body: m.site_integrations_cursor_h4_body({}, { locale }),
          },
        ],
        notes: [
          {
            id: "n1",
            text: m.site_integrations_cursor_n1(
              { command: "cursor-agent acp", configLine: "provider: cursor" },
              { locale }
            ),
          },
          { id: "n2", text: m.site_integrations_cursor_n2({}, { locale }) },
          { id: "n3", text: m.site_integrations_cursor_n3({}, { locale }) },
        ],
        relatedSlugs: ["claude-code", "codex", "gemini-cli"],
      };
    case "github-copilot-cli":
      return {
        ...base,
        metaDescription: m.site_integrations_copilot_meta({}, { locale }),
        lead: m.site_integrations_copilot_lead({}, { locale }),
        agentMd: `---\nname: copilot-dev\nprovider: copilot\n---\nImplement the requested change and summarize files touched and checks run.`,
        configToml: `[providers.copilot]\nsession_mcp_transport = "http"`,
        cliCommands: `compozy provider auth login copilot -o json\ncompozy provider auth status copilot --remote -o json\ncompozy session new --workspace . --agent copilot-dev --name copilot-slice`,
        highlights: [
          {
            id: "http-bridge",
            heading: m.site_integrations_copilot_h1_title({}, { locale }),
            body: m.site_integrations_copilot_h1_body({}, { locale }),
          },
          {
            id: "auth",
            heading: m.site_integrations_copilot_h2_title({}, { locale }),
            body: m.site_integrations_copilot_h2_body({}, { locale }),
          },
          {
            id: "models",
            heading: m.site_integrations_copilot_h3_title({}, { locale }),
            body: m.site_integrations_copilot_h3_body({}, { locale }),
          },
          {
            id: "permissions",
            heading: m.site_integrations_copilot_h4_title({}, { locale }),
            body: m.site_integrations_copilot_h4_body({}, { locale }),
          },
        ],
        notes: [
          { id: "n1", text: m.site_integrations_copilot_n1({}, { locale }) },
          { id: "n2", text: m.site_integrations_copilot_n2({}, { locale }) },
          { id: "n3", text: m.site_integrations_copilot_n3({}, { locale }) },
        ],
        relatedSlugs: ["claude-code", "codex", "cursor"],
      };
    case "gemini-cli":
      return {
        ...base,
        metaDescription: m.site_integrations_gemini_meta({}, { locale }),
        lead: m.site_integrations_gemini_lead({}, { locale }),
        agentMd: `---\nname: gemini-analyst\nprovider: gemini\nmodel: gemini-3.1-pro-preview\n---\nInspect the repository architecture and return a structured change plan.`,
        configToml: `[providers.gemini.models]\ndefault = "gemini-3.1-pro-preview"`,
        cliCommands: `compozy provider inspect gemini -o json\ncompozy session new --workspace . --agent gemini-analyst --name arch-audit`,
        highlights: [
          {
            id: "direct-acp",
            heading: m.site_integrations_gemini_h1_title({}, { locale }),
            body: m.site_integrations_gemini_h1_body({}, { locale }),
          },
          {
            id: "models",
            heading: m.site_integrations_gemini_h2_title({}, { locale }),
            body: m.site_integrations_gemini_h2_body({}, { locale }),
          },
          {
            id: "loops",
            heading: m.site_integrations_gemini_h3_title({}, { locale }),
            body: m.site_integrations_gemini_h3_body({}, { locale }),
          },
          {
            id: "surfaces",
            heading: m.site_integrations_gemini_h4_title({}, { locale }),
            body: m.site_integrations_gemini_h4_body({}, { locale }),
          },
        ],
        notes: [
          { id: "n1", text: m.site_integrations_gemini_n1({}, { locale }) },
          {
            id: "n2",
            text: m.site_integrations_gemini_n2({ table: "[providers.gemini]" }, { locale }),
          },
        ],
        relatedSlugs: ["claude-code", "codex", "antigravity"],
      };
    case "opencode":
      return {
        ...base,
        metaDescription: m.site_integrations_opencode_meta({}, { locale }),
        lead: m.site_integrations_opencode_lead({}, { locale }),
        agentMd: `---\nname: opencode-worker\nprovider: opencode\n---\nWork inside the assigned Git worktree and leave a clean summary for review.`,
        configToml: `[providers.opencode]\ncommand = "opencode acp"`,
        cliCommands: `compozy provider auth login opencode\ncompozy provider models --provider opencode\ncompozy session new --workspace . --agent opencode-worker --new-worktree`,
        highlights: [
          {
            id: "discovery",
            heading: m.site_integrations_opencode_h1_title({}, { locale }),
            body: m.site_integrations_opencode_h1_body({}, { locale }),
          },
          {
            id: "fallback",
            heading: m.site_integrations_opencode_h2_title({}, { locale }),
            body: m.site_integrations_opencode_h2_body({}, { locale }),
          },
          {
            id: "reasoning",
            heading: m.site_integrations_opencode_h3_title({}, { locale }),
            body: m.site_integrations_opencode_h3_body({}, { locale }),
          },
          {
            id: "worktrees",
            heading: m.site_integrations_opencode_h4_title({}, { locale }),
            body: m.site_integrations_opencode_h4_body({}, { locale }),
          },
        ],
        notes: [
          {
            id: "n1",
            text: m.site_integrations_opencode_n1(
              {
                nativeCmd: "opencode auth login",
                compozyCmd: "compozy provider auth login opencode",
              },
              { locale }
            ),
          },
          { id: "n2", text: m.site_integrations_opencode_n2({}, { locale }) },
        ],
        relatedSlugs: ["claude-code", "codex", "cursor"],
      };
    case "antigravity":
      return {
        ...base,
        metaDescription: m.site_integrations_antigravity_meta({}, { locale }),
        lead: m.site_integrations_antigravity_lead({}, { locale }),
        agentMd: `---\nname: antigravity-worker\nprovider: agy\npermissions:\n  mode: approve-all\n---\nComplete the assigned implementation slice and report changed files and test status.`,
        configToml: `[providers.agy]\ncommand = "agy acp"\nauth_acp_method = "oauth-personal"`,
        cliCommands: `compozy provider auth login agy --timeout 5m -o json\ncompozy provider inspect agy -o json\ncompozy session new --workspace . --agent antigravity-worker --name agy-run`,
        highlights: [
          {
            id: "oauth",
            heading: m.site_integrations_antigravity_h1_title({}, { locale }),
            body: m.site_integrations_antigravity_h1_body({}, { locale }),
          },
          {
            id: "reasoning",
            heading: m.site_integrations_antigravity_h2_title({}, { locale }),
            body: m.site_integrations_antigravity_h2_body({}, { locale }),
          },
          {
            id: "forms",
            heading: m.site_integrations_antigravity_h3_title({}, { locale }),
            body: m.site_integrations_antigravity_h3_body({}, { locale }),
          },
          {
            id: "cleanup",
            heading: m.site_integrations_antigravity_h4_title({}, { locale }),
            body: m.site_integrations_antigravity_h4_body({}, { locale }),
          },
        ],
        notes: [
          { id: "n1", text: m.site_integrations_antigravity_n1({}, { locale }) },
          { id: "n2", text: m.site_integrations_antigravity_n2({}, { locale }) },
          { id: "n3", text: m.site_integrations_antigravity_n3({}, { locale }) },
        ],
        relatedSlugs: ["gemini-cli", "claude-code", "codex"],
      };
  }
}
