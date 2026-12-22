import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import type { OsAttentionBadges } from "./attention-model";
import type { OsAppDescriptor } from "./app-catalog";
import type { OsAppId } from "./os-types";

const DOCK_ICON_IDS = [
  "sessions",
  "dashboard",
  "terminal",
  "browser",
  "agents",
  "files",
  "loops",
  "automations",
  "marketplace",
  "vault",
] as const;

export type DockIconId = (typeof DOCK_ICON_IDS)[number];

const DOCK_ICON_BY_APP = {
  session: "sessions",
  dashboard: "dashboard",
  terminal: "terminal",
  browser: "browser",
  agents: "agents",
  files: "files",
  loops: "loops",
  automations: "automations",
  marketplace: "marketplace",
  vault: "vault",
} as const satisfies Record<Exclude<OsAppId, "new-tab" | "settings" | "usage">, DockIconId>;

export function dockIconForApp(app: Pick<OsAppDescriptor, "id">): DockIconId {
  if (app.id === "new-tab" || app.id === "settings" || app.id === "usage") {
    throw new Error(`App ${app.id} is not available in the dock`);
  }
  return DOCK_ICON_BY_APP[app.id];
}

export function dockBadgeFor(
  app: Pick<OsAppDescriptor, "badge">,
  badges: OsAttentionBadges
): number | undefined {
  return app.badge ? badges[app.badge] : undefined;
}

/** OpenDesign dock name: app title, plus the exact needs-you count when present. */
export function dockItemAccessibleName(
  item: Pick<OsDockItemData, "name" | "badge" | "pendingLogins" | "audible">,
  locale: Locale = getLocale()
): string {
  const count = item.badge ?? 0;
  if (item.pendingLogins !== undefined && count > 0) {
    const tabs =
      count === 1
        ? m.shell_commands_1_browser_tab({}, { locale })
        : m.shell_commands_browser_tabs({ count }, { locale });
    const sound = item.audible ? m.shell_commands_plays_sound({}, { locale }) : "";
    const pending = item.pendingLogins > 0 ? m.shell_commands_sign_in_required({}, { locale }) : "";
    return item.name + " · " + tabs + sound + pending;
  }
  if (count === 1) return m.shell_commands_1_needs_you({ name: item.name }, { locale });
  if (count > 1) return m.shell_commands_need_you({ name: item.name, count }, { locale });
  return item.name;
}

export interface OsDockItemData {
  /** Stable app key. */
  id: string;
  /** App title used for the tooltip; the button name may append needs-you. */
  name: string;
  /** Presentational glyph identifier resolved by the dock component layer. */
  icon: DockIconId;
  /** Window is open. */
  running?: boolean;
  /** The focused window belongs to this app (selected plate in the rail). */
  active?: boolean;
  /** Attention count from a runtime projection; 0/undefined renders nothing. */
  badge?: number;
  /** Browser draws the pending sign-ins. Its tab count is only in the accessible name. */
  pendingLogins?: number;
  /** A Browser page plays sound. */
  audible?: boolean;
}
