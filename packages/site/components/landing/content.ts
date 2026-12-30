import * as m from "@compozy/i18n/messages/site_landing";
import type { Locale } from "@compozy/i18n";
/** Approved landing copy (`.compozy/tasks/landing-redesign/landing-copy.md`), kept as data so the sections stay layout. */
import {
  Bookmark,
  Compass,
  Folder,
  Gauge,
  Globe,
  HeartPulse,
  KeyRound,
  Layers,
  Monitor,
  MessageSquare,
  Plug,
  RefreshCw,
  Smartphone,
  Sparkles,
  Terminal,
  Users,
  Webhook,
  type LucideIcon,
} from "@compozy/ui/icons";

import { ASSET } from "@/components/landing/assets";
import {
  HOMEBREW_INSTALL_COMMAND,
  NPM_INSTALL_COMMAND,
  VERIFIED_INSTALLER_COMMAND,
} from "@/lib/release/install-commands";

export const INSTALL_COMMAND = VERIFIED_INSTALLER_COMMAND;

/** COPY.md §2 Hero Lock: category label, headline and subhead ship together, verbatim. */
export const heroCategory = (locale: Locale) => m.site_landing_category({}, { locale });
export const heroHeadline = (locale: Locale) => m.site_landing_headline({}, { locale });
export const heroSubhead = (locale: Locale) => m.site_landing_subhead({}, { locale });

/** Where the landing's calls to action lead. */
export const HREF = {
  download: "/download",
  docs: "/docs",
  computers: "/docs/computers",
  pricing: "/pricing",
  providers: "/docs/agents/providers",
  alwaysOn: "/docs/guides/watch-new-github-issues",
  loops: "/docs/loops",
  marketplace: "/marketplace",
  buildExtension: "/docs/extensions/develop",
  scenarios: "/docs/use-cases",
  changelog: "/changelog",
  sessions: "/docs/sessions",
  worktrees: "/docs/worktrees",
  automation: "/docs/automation",
  compare: "/compare",
  privacy: "/legal/privacy",
} as const;

export const QUOTES = [
  ["This tool is spectacular.", "Fabio Vedovelli"],
  ["At work, employee of the week is going to be Compozy.", "João"],
  ["I left it running and went to a family barbecue.", "Jefferson Veloso"],
] as const;

export const featuresFor = (
  locale: Locale
): ReadonlyArray<{
  tab: string;
  icon: LucideIcon;
  title: string;
  body: string;
  /** `null` until a capture of the current product exists: the window then shows `alt` as text. */
  shot: string | null;
  alt: string;
}> => [
  {
    tab: m.site_landing_sessions({}, { locale }),
    icon: MessageSquare,
    title: m.site_landing_sessions_title({}, { locale }),
    body: m.site_landing_sessions_body({}, { locale }),
    shot: ASSET.session,
    alt: m.site_landing_sessions_alt({}, { locale }),
  },
  {
    tab: m.site_landing_files({}, { locale }),
    icon: Folder,
    title: m.site_landing_files_title({}, { locale }),
    body: m.site_landing_files_body({}, { locale }),
    shot: ASSET.files,
    alt: m.site_landing_files_alt({}, { locale }),
  },
  {
    tab: "Terminal",
    icon: Terminal,
    title: m.site_landing_terminal_title({}, { locale }),
    body: m.site_landing_terminal_body({}, { locale }),
    shot: ASSET.terminal,
    alt: m.site_landing_terminal_alt({}, { locale }),
  },
  {
    tab: "Desktops",
    icon: Monitor,
    title: m.site_landing_desktop_title({}, { locale }),
    body: m.site_landing_desktop_body({}, { locale }),
    shot: ASSET.desktops,
    alt: m.site_landing_desktop_alt({}, { locale }),
  },
  {
    tab: m.site_landing_workspaces({}, { locale }),
    icon: Layers,
    title: m.site_landing_workspaces_title({}, { locale }),
    body: m.site_landing_workspaces_body({}, { locale }),
    shot: ASSET.workspaces,
    alt: m.site_landing_workspaces_alt({}, { locale }),
  },
  {
    tab: m.site_landing_profiles({}, { locale }),
    icon: Users,
    title: m.site_landing_profiles_title({}, { locale }),
    body: m.site_landing_profiles_body({}, { locale }),
    shot: ASSET.profiles,
    alt: m.site_landing_profiles_alt({}, { locale }),
  },
  {
    tab: m.site_landing_remote({}, { locale }),
    icon: Smartphone,
    title: m.site_landing_remote_title({}, { locale }),
    body: m.site_landing_remote_body({}, { locale }),
    shot: null,
    alt: m.site_landing_remote_alt({}, { locale }),
  },
];

export const detailsFor = (
  locale: Locale
): ReadonlyArray<readonly [LucideIcon, string, string]> => [
  [Globe, m.site_landing_browser({}, { locale }), m.site_landing_browser_body({}, { locale })],
  [Bookmark, m.site_landing_later({}, { locale }), m.site_landing_later_body({}, { locale })],
  [Folder, m.site_landing_bulk({}, { locale }), m.site_landing_bulk_body({}, { locale })],
  [Gauge, m.site_landing_usage({}, { locale }), m.site_landing_usage_body({}, { locale })],
  [RefreshCw, m.site_landing_update({}, { locale }), m.site_landing_update_body({}, { locale })],
  [KeyRound, "Vault", m.site_landing_vault_body({}, { locale })],
  [Webhook, "Hooks", m.site_landing_hooks_body({}, { locale })],
  [Sparkles, "Skills", m.site_landing_skills_body({}, { locale })],
  [Plug, m.site_landing_mcp({}, { locale }), m.site_landing_mcp_body({}, { locale })],
  [Compass, m.site_landing_models({}, { locale }), m.site_landing_models_body({}, { locale })],
  [HeartPulse, m.site_landing_health({}, { locale }), m.site_landing_health_body({}, { locale })],
];

export const COMPARE_COLUMNS = ["Synara", "T3 Code", "Hermes", "OpenClaw", "DIY stack"] as const;

export type CompareColumn = (typeof COMPARE_COLUMNS)[number];

type DocumentedColumn = Exclude<CompareColumn, "DIY stack">;

/** What a product documents, and the public page that says it. */
interface DocumentedCell {
  readonly value: string;
  readonly source: string;
}

export interface CompareRow {
  readonly label: string;
  readonly compozy: "check" | string;
  readonly competitors: Readonly<Record<DocumentedColumn, DocumentedCell>>;
  readonly diy: string;
}

export const comparedValue = (row: CompareRow, column: CompareColumn): string =>
  column === "DIY stack" ? row.diy : row.competitors[column].value;

/** When each `source` page below was last read. Read every page again before you change the date. */
export const comparisonDate = (locale: Locale) =>
  new Date("2026-12-24T00:00:00Z").toLocaleDateString(locale, {
    month: "long",
    day: "numeric",
    year: "numeric",
    timeZone: "UTC",
  });

/** The public documentation each product column was checked against. */
export const COMPARE_SOURCES: Record<DocumentedColumn, string> = {
  Synara: "https://www.trysynara.com/docs",
  "T3 Code": "https://github.com/pingdotgg/t3code",
  Hermes: "https://hermesagent.com/docs",
  OpenClaw: "https://docs.openclaw.ai",
};

const T3_USER_DOCS = "https://github.com/pingdotgg/t3code/blob/main/docs/user";

/** The comparison table. Each value says what the product documents, never how good it is. */
export const comparisonRows = (locale: Locale): readonly CompareRow[] => [
  {
    label: m.site_landing_current_agents({}, { locale }),
    compozy: "check",
    competitors: {
      Synara: {
        value: m.site_landing_yes({}, { locale }),
        source: "https://www.trysynara.com/docs/providers",
      },
      "T3 Code": {
        value: m.site_landing_yes({}, { locale }),
        source: "https://github.com/pingdotgg/t3code",
      },
      Hermes: {
        value: m.site_landing_own({}, { locale }),
        source: "https://hermesagent.com/docs",
      },
      OpenClaw: {
        value: "Plugin",
        source: "https://docs.openclaw.ai/tools/acp-agents",
      },
    },
    diy: m.site_landing_manual({}, { locale }),
  },
  {
    label: m.site_landing_comparison_always({}, { locale }),
    compozy: "check",
    competitors: {
      Synara: {
        value: m.site_landing_paid({}, { locale }),
        source: "https://www.trysynara.com/docs/features/mates",
      },
      "T3 Code": {
        value: m.site_landing_scheduled_tasks({}, { locale }),
        source: `${T3_USER_DOCS}/project-settings.md`,
      },
      Hermes: {
        value: m.site_landing_scheduled_tasks({}, { locale }),
        source: "https://hermesagent.com/docs/user-guide/features/cron",
      },
      OpenClaw: {
        value: m.site_landing_scheduled_tasks({}, { locale }),
        source: "https://docs.openclaw.ai/gateway/heartbeat",
      },
    },
    diy: "Scripts",
  },
  {
    label: m.site_landing_board({}, { locale }),
    compozy: "check",
    competitors: {
      Synara: {
        value: "Kanban",
        source: "https://www.trysynara.com/docs/features/tasks-and-inbox",
      },
      "T3 Code": {
        value: m.site_landing_list({}, { locale }),
        source: `${T3_USER_DOCS}/thread-sidebar.md`,
      },
      Hermes: {
        value: "Kanban",
        source: "https://hermesagent.com/docs/user-guide/features/kanban",
      },
      OpenClaw: {
        value: "Plugin",
        source: "https://docs.openclaw.ai/plugins/workboard",
      },
    },
    diy: m.site_landing_no({}, { locale }),
  },
  {
    label: m.site_landing_schedules({}, { locale }),
    compozy: "check",
    competitors: {
      Synara: {
        value: m.site_landing_schedules_only({}, { locale }),
        source: "https://www.trysynara.com/docs/workflows/automations",
      },
      "T3 Code": {
        value: m.site_landing_yes({}, { locale }),
        source: `${T3_USER_DOCS}/workflows.md`,
      },
      Hermes: {
        value: m.site_landing_yes({}, { locale }),
        source: "https://hermesagent.com/docs/user-guide/features/loops",
      },
      OpenClaw: {
        value: m.site_landing_yes({}, { locale }),
        source: "https://docs.openclaw.ai/automation/cron-jobs",
      },
    },
    diy: m.site_landing_glued({}, { locale }),
  },
  {
    label: m.site_landing_access({}, { locale }),
    compozy: "Free + Pro",
    competitors: {
      Synara: {
        value: m.site_landing_paid({}, { locale }),
        source: "https://www.trysynara.com/docs/features/remote-connections",
      },
      "T3 Code": {
        value: m.site_landing_yes({}, { locale }),
        source: `${T3_USER_DOCS}/remote-access.md`,
      },
      Hermes: {
        value: m.site_landing_yes({}, { locale }),
        source: "https://hermesagent.com/docs/user-guide/mobile",
      },
      OpenClaw: {
        value: m.site_landing_hosted({}, { locale }),
        source: "https://docs.openclaw.ai/platforms/ios",
      },
    },
    diy: "Tailscale + SSH",
  },
  {
    label: m.site_landing_source({}, { locale }),
    compozy: "check",
    competitors: {
      Synara: {
        value: "MIT",
        source: "https://github.com/Emanuele-web04/synara/blob/main/LICENSE",
      },
      "T3 Code": {
        value: "MIT",
        source: "https://github.com/pingdotgg/t3code/blob/main/LICENSE",
      },
      Hermes: {
        value: "MIT",
        source: "https://github.com/NousResearch/hermes-agent/blob/main/LICENSE",
      },
      OpenClaw: {
        value: "MIT",
        source: "https://github.com/openclaw/openclaw/blob/main/LICENSE",
      },
    },
    diy: m.site_landing_mixed({}, { locale }),
  },
];

/** Official terminal install methods (ADR-014 §3; source builds live in the contributor guide). */
export const OFFICIAL_INSTALL_METHODS = [
  { id: "Installer", command: VERIFIED_INSTALLER_COMMAND },
  { id: "Homebrew", command: HOMEBREW_INSTALL_COMMAND },
  { id: "npm", command: NPM_INSTALL_COMMAND },
] as const;

/** First-run steps after any official install method (ADR-014 §3: includes Sign in). */
export const installSteps = (
  locale: Locale
): ReadonlyArray<{ title: string; command: string; note?: string }> => [
  {
    title: m.site_landing_pick({}, { locale }),
    command: "compozy install",
    note: m.site_landing_pick_note({}, { locale }),
  },
  {
    title: m.site_landing_sign_in({}, { locale }),
    command: "compozy account login",
    note: m.site_landing_sign_in_note({}, { locale }),
  },
  {
    title: m.site_landing_start({}, { locale }),
    command: "compozy session new --agent general --name first-run",
    note: m.site_landing_start_note({}, { locale }),
  },
];
