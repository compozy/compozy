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
  shot: string;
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
    tab: "Workspaces",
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
    tab: "Gateway",
    icon: Globe,
    title: m.site_landing_gateway_title({}, { locale }),
    body: m.site_landing_gateway_body({}, { locale }),
    shot: ASSET.gateway,
    alt: m.site_landing_gateway_alt({}, { locale }),
  },
];

export const detailsFor = (
  locale: Locale
): ReadonlyArray<readonly [LucideIcon, string, string]> => [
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

export interface CompareRow {
  readonly label: string;
  readonly compozy: "check" | string;
  readonly competitors: Readonly<Record<CompareColumn, string>>;
}

/** When each product's public documentation was last checked for the table below. */
export const comparisonDate = (locale: Locale) =>
  new Date("2026-11-23T00:00:00Z").toLocaleDateString(locale, {
    month: "long",
    day: "numeric",
    year: "numeric",
    timeZone: "UTC",
  });

/** The public documentation each product column was checked against. */
export const COMPARE_SOURCES: Record<Exclude<CompareColumn, "DIY stack">, string> = {
  Synara: "https://www.trysynara.com/docs",
  "T3 Code": "https://github.com/pingdotgg/t3code",
  Hermes: "https://hermes-agent.nousresearch.com/docs",
  OpenClaw: "https://docs.openclaw.ai",
};

/**
 * Updated comparison table (ADR-014 §3, `remote-computers-09-computers-section`): lists CompozyOS's
 * Free + Pro remote tier alongside Synara's paid plan and replaces "Local-first and MIT" with
 * "Runs on your computers. Open source (MIT)."
 */
export const comparisonRows = (locale: Locale): readonly CompareRow[] => [
  {
    label: m.site_landing_current_agents({}, { locale }),
    compozy: "check",
    competitors: {
      Synara: m.site_landing_yes({}, { locale }),
      "T3 Code": m.site_landing_yes({}, { locale }),
      Hermes: m.site_landing_own({}, { locale }),
      OpenClaw: m.site_landing_own({}, { locale }),
      "DIY stack": m.site_landing_manual({}, { locale }),
    },
  },
  {
    label: m.site_landing_comparison_always({}, { locale }),
    compozy: "check",
    competitors: {
      Synara: m.site_landing_no({}, { locale }),
      "T3 Code": m.site_landing_no({}, { locale }),
      Hermes: m.site_landing_limited({}, { locale }),
      OpenClaw: m.site_landing_cron({}, { locale }),
      "DIY stack": "Scripts",
    },
  },
  {
    label: m.site_landing_board({}, { locale }),
    compozy: "check",
    competitors: {
      Synara: m.site_landing_list({}, { locale }),
      "T3 Code": m.site_landing_list({}, { locale }),
      Hermes: m.site_landing_no({}, { locale }),
      OpenClaw: m.site_landing_no({}, { locale }),
      "DIY stack": m.site_landing_no({}, { locale }),
    },
  },
  {
    label: m.site_landing_schedules({}, { locale }),
    compozy: "check",
    competitors: {
      Synara: m.site_landing_no({}, { locale }),
      "T3 Code": m.site_landing_no({}, { locale }),
      Hermes: m.site_landing_basic({}, { locale }),
      OpenClaw: m.site_landing_basic({}, { locale }),
      "DIY stack": m.site_landing_glued({}, { locale }),
    },
  },
  {
    label: m.site_landing_access({}, { locale }),
    compozy: "Free + Pro",
    competitors: {
      Synara: m.site_landing_paid({}, { locale }),
      "T3 Code": "SSH",
      Hermes: m.site_landing_no({}, { locale }),
      OpenClaw: m.site_landing_hosted({}, { locale }),
      "DIY stack": "Tailscale + SSH",
    },
  },
  {
    label: m.site_landing_source({}, { locale }),
    compozy: "check",
    competitors: {
      Synara: m.site_landing_closed({}, { locale }),
      "T3 Code": "MIT",
      Hermes: m.site_landing_open({}, { locale }),
      OpenClaw: "MIT",
      "DIY stack": m.site_landing_mixed({}, { locale }),
    },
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
