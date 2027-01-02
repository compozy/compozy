import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_nav";
import {
  Activity,
  AppWindow,
  Bell,
  Cable,
  Command,
  Cpu,
  Gauge,
  Globe,
  Keyboard,
  Laptop,
  Palette,
  PanelTop,
  Puzzle,
  Route,
  SlidersHorizontal,
  Store,
  Tag,
  Terminal,
  UserRound,
  UsersRound,
  Webhook,
  Wrench,
  Zap,
} from "@compozy/ui/icons";
import { foldSearchText } from "@compozy/ui";

import type {
  SettingsSectionDescriptor,
  SettingsSectionGroup,
  SettingsSectionSlug,
} from "../types";
import { DEFAULT_SETTINGS_SECTION_SLUG, retiredSettingsSectionReplacement } from "./section-paths";

/**
 * Daemon sections + browser Appearance, grouped so the nav reads as a mental
 * model (design system §03): Workspace = "how my work is set up", Personal =
 * "how I like to work", Runtime = "what my agents can do", System = "how
 * CompozyOS itself behaves".
 * Keywords feed the sidebar search.
 */
const sectionDefinitions = [
  {
    slug: "general",
    label: m.settings_nav_general,
    icon: SlidersHorizontal,
    group: "workspace",
    keywords: m.settings_nav_general_keywords,
  },
  {
    slug: "terminal",
    label: m.settings_nav_terminal,
    icon: Terminal,
    group: "workspace",
    keywords: m.settings_nav_terminal_keywords,
  },
  {
    slug: "browser",
    label: m.settings_nav_browser,
    icon: Globe,
    group: "workspace",
    keywords: m.settings_nav_browser_keywords,
  },
  {
    slug: "appearance",
    label: m.settings_nav_appearance,
    icon: Palette,
    group: "workspace",
    keywords: m.settings_nav_appearance_keywords,
  },
  {
    slug: "layouts",
    label: m.settings_nav_layouts,
    icon: PanelTop,
    group: "workspace",
    keywords: m.settings_nav_layouts_keywords,
  },
  {
    slug: "profiles",
    label: m.settings_nav_profiles,
    icon: UsersRound,
    group: "workspace",
    keywords: m.settings_nav_profiles_keywords,
  },
  {
    slug: "labels",
    label: m.settings_nav_labels,
    icon: Tag,
    group: "workspace",
    keywords: m.settings_nav_labels_keywords,
  },
  {
    slug: "providers",
    label: m.settings_nav_providers,
    icon: Cpu,
    group: "workspace",
    keywords: m.settings_nav_providers_keywords,
  },
  {
    slug: "provider-usage",
    label: m.settings_nav_provider_usage,
    icon: Gauge,
    group: "workspace",
    keywords: m.settings_nav_provider_usage_keywords,
  },
  {
    slug: "roles",
    label: m.settings_nav_roles,
    icon: Route,
    group: "runtime",
    keywords: m.settings_nav_roles_keywords,
  },
  {
    slug: "skills",
    label: m.settings_nav_skills,
    icon: Wrench,
    group: "runtime",
    keywords: m.settings_nav_skills_keywords,
  },
  {
    slug: "mcp",
    label: m.settings_nav_mcp,
    icon: Cable,
    group: "runtime",
    keywords: m.settings_nav_mcp_keywords,
  },
  {
    slug: "automation",
    label: m.settings_nav_automation,
    icon: Zap,
    group: "runtime",
    keywords: m.settings_nav_automation_keywords,
  },
  {
    slug: "computers",
    label: m.settings_nav_computers,
    icon: Laptop,
    group: "system",
    keywords: m.settings_nav_computers_keywords,
  },
  {
    slug: "desktop-apps",
    label: m.settings_nav_desktop_apps,
    icon: AppWindow,
    group: "system",
    keywords: m.settings_nav_desktop_apps_keywords,
  },
  {
    slug: "account",
    label: m.settings_nav_account,
    icon: UserRound,
    group: "operator",
    keywords: m.settings_nav_account_keywords,
  },
  {
    slug: "shortcuts",
    label: m.settings_nav_shortcuts,
    icon: Keyboard,
    group: "operator",
    keywords: m.settings_nav_shortcuts_keywords,
  },
  {
    slug: "palette",
    label: m.settings_nav_palette,
    icon: Command,
    group: "operator",
    keywords: m.settings_nav_palette_keywords,
  },
  {
    slug: "attention",
    label: m.settings_nav_attention,
    icon: Bell,
    group: "operator",
    keywords: m.settings_nav_attention_keywords,
  },
  {
    slug: "observability",
    label: m.settings_nav_observability,
    icon: Activity,
    group: "operator",
    keywords: m.settings_nav_observability_keywords,
  },
  {
    slug: "hooks",
    label: m.settings_nav_hooks,
    icon: Webhook,
    group: "system",
    keywords: m.settings_nav_hooks_keywords,
  },
  {
    slug: "extensions",
    label: m.settings_nav_extensions,
    icon: Puzzle,
    group: "system",
    keywords: m.settings_nav_extensions_keywords,
  },
  {
    slug: "marketplace",
    label: m.settings_nav_marketplace,
    icon: Store,
    group: "system",
    keywords: m.settings_nav_marketplace_keywords,
  },
] as const;

const groupDefinitions = [
  { id: "workspace", label: m.settings_nav_group_workspace },
  { id: "operator", label: m.settings_nav_group_operator },
  { id: "runtime", label: m.settings_nav_group_runtime },
  { id: "system", label: m.settings_nav_group_system },
] as const;

export function getSettingsSectionGroups(
  locale: Locale = getLocale()
): ReadonlyArray<{ id: SettingsSectionGroup; label: string }> {
  return groupDefinitions.map(({ id, label }) => ({ id, label: label({}, { locale }) }));
}

interface SearchableSection extends SettingsSectionDescriptor {
  searchText: string;
}

const sectionsByLocale = new Map<Locale, readonly SearchableSection[]>();

function getSettingsSections(locale: Locale): readonly SearchableSection[] {
  const cached = sectionsByLocale.get(locale);
  if (cached) return cached;
  const sections = sectionDefinitions.map(({ label, keywords, ...section }) => {
    const title = label({}, { locale });
    const terms = keywords({}, { locale });
    const english =
      locale === "en"
        ? ""
        : [label({}, { locale: "en" }), keywords({}, { locale: "en" })].join(" ");
    return {
      ...section,
      label: title,
      keywords: terms,
      searchText: foldSearchText([title, terms, english].join(" ")),
    };
  });
  sectionsByLocale.set(locale, sections);
  return sections;
}

/** Fixed English metadata for prototypes. Live settings use the locale-aware accessors. */
export const SETTINGS_SECTIONS = getSettingsSections("en");
export const SETTINGS_SECTION_GROUPS = getSettingsSectionGroups("en");

export const SETTINGS_SECTION_SLUGS: readonly SettingsSectionSlug[] = SETTINGS_SECTIONS.map(
  section => section.slug
);

export function findSettingsSection(
  slug: string | undefined | null,
  locale: Locale = getLocale()
): SettingsSectionDescriptor | undefined {
  if (!slug) {
    return undefined;
  }

  return getSettingsSections(locale).find(section => section.slug === slug);
}

/**
 * The section a settings window route names (`/settings/<slug>`): a retired slug resolves to the
 * section that absorbed it, and a bare or unknown segment opens the first section.
 */
export function settingsSectionSlugFromPathname(pathname: string): SettingsSectionSlug {
  const raw = pathname.split("/")[2] ?? "";
  const segment = retiredSettingsSectionReplacement(raw) ?? raw;
  return (
    sectionDefinitions.find(section => section.slug === segment)?.slug ??
    DEFAULT_SETTINGS_SECTION_SLUG
  );
}

export { SETTINGS_ROOT_PATH, settingsSectionPath } from "./section-paths";

export function filterSettingsSections(
  query: string,
  locale: Locale = getLocale()
): readonly SettingsSectionDescriptor[] {
  const sections = getSettingsSections(locale);
  const normalized = foldSearchText(query.trim());
  if (!normalized) return sections;
  return sections.filter(section => section.searchText.indexOf(normalized) !== -1);
}
