import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import {
  Suspense,
  ViewTransition,
  lazy,
  useDeferredValue,
  type ComponentType,
  type LazyExoticComponent,
} from "react";
import { useQuery } from "@tanstack/react-query";

import { VIEW_TRANSITION_CLASS } from "@compozy/ui";

import { useListingSearchShortcut } from "@/hooks/use-listing-search-shortcut";
import { isHostedOriginCandidate } from "@/lib/hosted-browser-auth";
import { accountStatusOptions } from "@/systems/account";
import { OsWindowErrorBoundary } from "../../components/os-window-error-boundary";
import type { OsWindowRoute } from "../../lib/os-types";
import { SettingsWindowNav } from "./settings-window-nav";
import { useProfileFlowIntent } from "./use-profile-flow-intent";
import { useProviderProxyTarget } from "./use-provider-proxy-target";
import { useSettingsWindowRoute } from "./use-settings-window-route";
import {
  findSettingsSection,
  mcpAuthNoticeIdFromSearch,
  mcpAuthNoticeTargetFromSearch,
  SettingsPageState,
  settingsSectionSlugFromPathname,
  type MCPAuthNoticeTarget,
  type ProviderProxyTarget,
} from "@/systems/settings";
import {
  restartReportTargetFromSearch,
  type RestartReportTarget,
} from "@/systems/settings/lib/restart-notice-target";
import { useDaemonConnectionStatus } from "@/systems/status";

export interface SettingsSectionPageProps {
  focusCommandId?: string;
  /** The MCP server whose ended sign-in a notice opened Settings › MCP servers on. */
  mcpAuthTarget?: MCPAuthNoticeTarget;
  /** The restart that a notice opened Settings › General on. */
  restartTarget?: RestartReportTarget;
  /** Initial owning computer/profile when Manage labels opens Settings › Labels. */
  labelOwner?: { computerId?: string; profile?: string };
  /** The part of the Provider proxy group that a link opened Settings › Providers on. */
  proxyTarget?: ProviderProxyTarget;
  onProxyTargetShown?: () => void;
}

type SectionComponent = ComponentType<SettingsSectionPageProps>;

/**
 * Section pages stay in their route-colocated modules (the views are rehosted
 * unchanged); each loads on demand so the settings window ships no section
 * code it is not showing. Keys mirror the nav's `SETTINGS_SECTIONS` slugs.
 */
const SECTION_LOADERS = {
  general: () =>
    import("@/routes/_app/settings/-general-settings-page").then(m => ({
      default: m.GeneralSettingsPage,
    })),
  terminal: () =>
    import("@/routes/_app/settings/-terminal-settings-page").then(m => ({
      default: m.TerminalSettingsPage,
    })),
  browser: () =>
    import("@/routes/_app/settings/-browser-settings-page").then(m => ({
      default: m.BrowserSettingsPage,
    })),
  appearance: () =>
    import("./appearance-settings-pane").then(m => ({
      default: m.AppearanceSettingsPane,
    })),
  layouts: () =>
    import("@/routes/_app/settings/-layouts-settings-page").then(m => ({
      default: m.LayoutsSettingsPage,
    })),
  shortcuts: () =>
    import("@/routes/_app/settings/-shortcuts-settings-page").then(m => ({
      default: m.ShortcutsSettingsPage,
    })),
  providers: () =>
    import("@/routes/_app/settings/-providers-settings-page").then(m => ({
      default: m.ProvidersSettingsPage,
    })),
  "provider-usage": () =>
    import("@/routes/_app/settings/-provider-usage-settings-page").then(m => ({
      default: m.ProviderUsageSettingsPage,
    })),
  roles: () =>
    import("@/routes/_app/settings/-roles-settings-page").then(m => ({
      default: m.RolesSettingsPage,
    })),
  skills: () =>
    import("@/routes/_app/settings/-skills-settings-page").then(m => ({
      default: m.SkillsSettingsPage,
    })),
  mcp: () =>
    import("@/routes/_app/settings/-mcp-settings-page").then(m => ({
      default: m.MCPSettingsPage,
    })),
  automation: () =>
    import("@/routes/_app/settings/-automation-settings-page").then(m => ({
      default: m.AutomationSettingsPage,
    })),
  computers: () =>
    import("@/routes/_app/settings/-computers-settings-page").then(m => ({
      default: m.ComputersSettingsPage,
    })),
  account: () =>
    import("@/routes/_app/settings/-account-settings-page").then(m => ({
      default: m.AccountSettingsPage,
    })),
  gateway: () =>
    import("@/routes/_app/settings/-computers-settings-page").then(m => ({
      default: m.ComputersSettingsPage,
    })),
  profiles: () =>
    import("@/routes/_app/settings/-profiles-settings-page").then(m => ({
      default: m.ProfilesSettingsPage,
    })),
  labels: () =>
    import("@/routes/_app/settings/-labels-settings-page").then(m => ({
      default: m.LabelsSettingsPage,
    })),
  palette: () =>
    import("@/routes/_app/settings/-palette-settings-page").then(m => ({
      default: m.PaletteSettingsPage,
    })),
  attention: () =>
    import("@/routes/_app/settings/-attention-settings-page").then(m => ({
      default: m.AttentionSettingsPage,
    })),
  observability: () =>
    import("@/routes/_app/settings/-observability-settings-page").then(m => ({
      default: m.ObservabilitySettingsPage,
    })),
  hooks: () =>
    import("@/routes/_app/settings/-hooks-settings-page").then(m => ({
      default: m.HooksSettingsPage,
    })),
  extensions: () =>
    import("@/routes/_app/settings/-extensions-settings-page").then(m => ({
      default: m.ExtensionsSettingsPage,
    })),
  marketplace: () =>
    import("@/routes/_app/settings/-marketplace-settings-page").then(m => ({
      default: m.MarketplaceSettingsPage,
    })),
} satisfies Record<string, () => Promise<{ default: SectionComponent }>>;

type MappedSectionSlug = keyof typeof SECTION_LOADERS;

/** Warms a section chunk (link hover/focus) so the switch has no wait. */
function preloadSettingsSection(slug: string): void {
  if (!(slug in SECTION_LOADERS)) return;
  const load: () => Promise<{ default: SectionComponent }> =
    SECTION_LOADERS[slug as MappedSectionSlug];
  void load().catch(() => undefined);
}

const SECTION_PAGES = Object.fromEntries(
  (Object.keys(SECTION_LOADERS) as MappedSectionSlug[]).map(slug => {
    const load: () => Promise<{ default: SectionComponent }> = SECTION_LOADERS[slug];
    return [slug, lazy(load)];
  })
) as Record<MappedSectionSlug, LazyExoticComponent<SectionComponent>>;

function focusCommandFromSearch(search: Record<string, unknown>): string | undefined {
  const command = search.command;
  if (typeof command !== "string") return undefined;
  const normalized = command.trim();
  return normalized === "" ? undefined : normalized;
}

/**
 * The section page area. The window's route lives in an external store, whose updates always
 * render urgently and so never animate; the deferred slug is the one React can move in a
 * transition. The nav follows the route at once, while the page keeps showing the previous section
 * (never a loading frame) until the next one's code is ready, then cross-fades to it. The boundary
 * is keyed by section and listens for enter and exit only: an `update` boundary here would also
 * fade the whole page for every transition-lane change inside it (a dialog opening, a deferred
 * value settling), which is a large snapshot for no swap. A render failure stays inside the section
 * (the keyed transition remounts the boundary per section), so the nav keeps working and another
 * section still opens.
 */
function resolveOutletSectionProps(shownSlug: MappedSectionSlug, search: Record<string, unknown>) {
  const focusCommandId = shownSlug === "shortcuts" ? focusCommandFromSearch(search) : undefined;
  const mcpAuthTarget = shownSlug === "mcp" ? mcpAuthNoticeTargetFromSearch(search) : undefined;
  // The page keeps its unsaved changes, so a restart notice never remounts it.
  const restartTarget = shownSlug === "general" ? restartReportTargetFromSearch(search) : undefined;
  const labelOwner =
    shownSlug === "labels"
      ? {
          computerId: typeof search.computer === "string" ? search.computer : undefined,
          profile: typeof search.profile === "string" ? search.profile : undefined,
        }
      : undefined;
  // Each notice is its own activation: a later notice for the same target resets the lane,
  // search and selection, while the operator's own selection holds until then.
  const mcpAuthActivation = mcpAuthTarget
    ? JSON.stringify([mcpAuthNoticeIdFromSearch(search) ?? null, mcpAuthTarget])
    : shownSlug === "labels" && (labelOwner?.computerId || labelOwner?.profile)
      ? JSON.stringify([labelOwner.computerId ?? null, labelOwner.profile ?? null])
      : undefined;
  return { focusCommandId, mcpAuthTarget, restartTarget, labelOwner, mcpAuthActivation };
}

function SettingsSectionOutlet({
  activeSlug,
  route,
  windowId,
}: {
  activeSlug: MappedSectionSlug;
  route: OsWindowRoute;
  windowId: string;
}) {
  const locale = useLocale();
  const shownSlug = useDeferredValue(activeSlug);
  const SectionPage = SECTION_PAGES[shownSlug];
  const { focusCommandId, mcpAuthTarget, restartTarget, labelOwner, mcpAuthActivation } =
    resolveOutletSectionProps(shownSlug, route.search);
  const proxy = useProviderProxyTarget(windowId, activeSlug === "providers" ? route : undefined);

  return (
    <div
      aria-busy={activeSlug === shownSlug ? undefined : true}
      className="relative flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden"
      data-testid="settings-shell-outlet"
    >
      <Suspense fallback={<SettingsPageState slug={shownSlug} state="loading" />}>
        <ViewTransition
          key={shownSlug}
          default="none"
          enter={VIEW_TRANSITION_CLASS.fade}
          exit={VIEW_TRANSITION_CLASS.fade}
        >
          <OsWindowErrorBoundary
            title={
              findSettingsSection(shownSlug, locale)?.label ?? m.shell_apps_settings({}, { locale })
            }
          >
            <SectionPage
              // Another notice remounts the page, which seeds its lane and selection.
              key={mcpAuthActivation}
              focusCommandId={focusCommandId}
              mcpAuthTarget={mcpAuthTarget}
              restartTarget={restartTarget}
              labelOwner={labelOwner}
              onProxyTargetShown={proxy.shown}
              proxyTarget={shownSlug === "providers" ? proxy.target : undefined}
            />
          </OsWindowErrorBoundary>
        </ViewTransition>
      </Suspense>
    </div>
  );
}

/**
 * The settings window: section nav + the active section page, driven by the
 * window's WM location (not router matches) so an unfocused settings window
 * keeps showing its own section (ADR-002 rule 6).
 */
export function SettingsWindow({ windowId }: { windowId: string }) {
  const { coordinator, route, searchEnabled } = useSettingsWindowRoute(windowId);
  // Neutral content clicks focus the desktop ancestor, outside this window's
  // bubbling path. Reuse the document shortcut while this window owns focus.
  const searchInputRef = useListingSearchShortcut(searchEnabled);
  const connection = useDaemonConnectionStatus();
  const activeSlug = settingsSectionSlugFromPathname(route.pathname);
  const hosted = isHostedOriginCandidate();
  const accountQuery = useQuery(accountStatusOptions(!hosted));
  const recentSignInsCount = accountQuery.data?.recent_sign_ins?.length ?? 0;
  useProfileFlowIntent(windowId, activeSlug === "profiles" ? route : undefined);

  // The container declaration lives on the outer wrapper: an element cannot
  // resolve a container query against itself, so the flex switch sits one
  // level down where the Settings takeover container query reads this wrapper's inline size.
  return (
    <div className="@container flex min-h-0 flex-1 flex-col overflow-hidden">
      {/* Section switches are sibling navigation: the outlet's <ViewTransition> owns their
          animation and the nav rail stays put, so the window-manager drill must not also
          snapshot and slide the whole body (tokens-runtime.css). History is unchanged. */}
      <div
        className="flex min-h-0 flex-1 flex-col @min-settings-takeover:flex-row"
        data-owns-view-transition=""
        data-testid="settings-shell"
      >
        <SettingsWindowNav
          activeSlug={activeSlug}
          badges={
            recentSignInsCount > 0
              ? { account: { count: recentSignInsCount, tone: "warning" } }
              : undefined
          }
          connection={connection}
          onNavigate={next => coordinator.userNavigate(next)}
          onPreload={preloadSettingsSection}
          searchInputRef={searchInputRef}
        />
        <SettingsSectionOutlet activeSlug={activeSlug} route={route} windowId={windowId} />
      </div>
    </div>
  );
}
