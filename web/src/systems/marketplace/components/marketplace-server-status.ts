import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import type { ExtensionEntry } from "@/systems/extensions";
import { formatStatusLabel, type SettingsMCPServerEntry } from "@/systems/settings";

import type { MarketplaceExtensionServer } from "../types";

type MarketplaceServerStatusTone = "success" | "warning" | "neutral";

interface MarketplaceServerStatusView {
  /** The daemon word this view was read from (`running`, `needs_authorization`, …). */
  key: string;
  label: string;
  tone: MarketplaceServerStatusTone;
}

/**
 * Daemon vocabulary for a published extension server (`MarketplaceServerPayload.status`), mapped
 * to the status-word grammar of the boards: running success · needs authorization warning ·
 * stopped/disabled hollow. Words the daemon adds later fall through neutral, never invented.
 */
const statusWordsForLocale = (
  locale = getLocale()
): Record<string, Omit<MarketplaceServerStatusView, "key">> => ({
  running: { label: m.marketplace_running({}, { locale }), tone: "success" },
  needs_authorization: {
    label: m.marketplace_needs_authorization({}, { locale }),
    tone: "warning",
  },
  needs_configuration: {
    label: m.marketplace_needs_configuration({}, { locale }),
    tone: "warning",
  },
  disabled: { label: m.marketplace_disabled({}, { locale }), tone: "neutral" },
  stopped: { label: m.marketplace_stopped({}, { locale }), tone: "neutral" },
  unknown: { label: m.marketplace_unknown({}, { locale }), tone: "neutral" },
});

function marketplaceServerStatus(
  status: string | undefined,
  locale = getLocale()
): MarketplaceServerStatusView | null {
  const key = status?.trim();
  if (!key) return null;
  const word = statusWordsForLocale(locale)[key];
  return word ? { key, ...word } : { key, label: formatStatusLabel(key, locale), tone: "neutral" };
}

interface InstalledServerStatus {
  status: MarketplaceServerStatusView;
  /** The server the row's Authorize targets; null when no single server owns the word. */
  server: MarketplaceExtensionServer | null;
}

/**
 * One status word per Installed row. Readiness wins: `missing_inputs` is daemon truth that no
 * server can start; then the first server needing authorization (so Authorize targets it); then
 * the collective disabled/running words; else the first server's own word.
 */
function installedExtensionServerStatus(
  extension: ExtensionEntry,
  locale = getLocale()
): InstalledServerStatus | null {
  const servers = extension.mcp_servers;
  if (servers.length === 0) return null;
  if (extension.missing_inputs.length > 0) {
    return { status: marketplaceServerStatus("needs_configuration", locale)!, server: null };
  }
  const needsAuthorization = servers.find(server => server.status === "needs_authorization");
  if (needsAuthorization) {
    return {
      status: marketplaceServerStatus("needs_authorization", locale)!,
      server: needsAuthorization,
    };
  }
  if (servers.every(server => server.status === "disabled")) {
    return { status: marketplaceServerStatus("disabled", locale)!, server: servers[0] ?? null };
  }
  const running = servers.find(server => server.status === "running");
  if (running) return { status: marketplaceServerStatus("running", locale)!, server: running };
  const first = servers[0]!;
  const status = marketplaceServerStatus(first.status, locale);
  return status ? { status, server: first } : null;
}

const AUTH_RUNTIME_STATES = new Set([
  "auth_required",
  "auth_expired",
  "auth_invalid",
  "auth_refresh_failed",
]);

/**
 * The same projection the daemon applies to `MarketplaceServerPayload.status`, read from a live
 * Settings definition so the word moves as soon as an authorization lands.
 */
function liveExtensionServerStatus(
  entry: SettingsMCPServerEntry,
  locale = getLocale()
): MarketplaceServerStatusView | null {
  const state = entry.runtime_status?.state;
  if (!state) return null;
  if (state === "ready") return marketplaceServerStatus("running", locale);
  if (AUTH_RUNTIME_STATES.has(state)) return marketplaceServerStatus("needs_authorization", locale);
  return marketplaceServerStatus("stopped", locale);
}

export { installedExtensionServerStatus, liveExtensionServerStatus, marketplaceServerStatus };
export type { InstalledServerStatus, MarketplaceServerStatusTone, MarketplaceServerStatusView };
