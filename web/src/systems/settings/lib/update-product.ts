import { type Locale, getLocale } from "@compozy/i18n";
import * as desktopUpdate from "@compozy/i18n/messages/desktop_update";
import * as m from "@compozy/i18n/messages/settings_forms";
import type { PillTone } from "@compozy/ui";

import type {
  SettingsUpdateHolder,
  SettingsUpdateStatus,
  SettingsUpdateStatusKind,
  SettingsUpdateTargetSet,
} from "../types";
import {
  settingsUpdateApplicableTargets,
  settingsUpdateStatusLabel,
  settingsUpdateStatusTone,
  settingsUpdateTracks,
  type SettingsUpdateTrackView,
} from "./update-presentation";

/**
 * One product update, as the person using CompozyOS sees it.
 *
 * The daemon keeps two tracks (runtime and desktop app) and applies them as one
 * durable operation; that split is plumbing. This view folds both tracks into a
 * single status, version, and action so no surface ever asks the user to reason
 * about which part of the product is updating.
 */
export interface SettingsProductUpdateView {
  status: SettingsUpdateStatusKind;
  tone: PillTone;
  statusLabel: string;
  /** The product version the daemon runs today. */
  currentVersion: string;
  /** The version on offer, or `null` when nothing newer is pending. */
  latestVersion: string | null;
  releaseUrl: string | null;
  /** One plain sentence where the state needs explaining, else `null`. */
  description: string | null;
  /** The manual upgrade command for any part still behind, shown verbatim. */
  recommendation: string | null;
  /**
   * The package command that replaces a failed in-app desktop install, shown verbatim, with the
   * release package a deb command names. Independent of the runtime recommendation.
   */
  appInstall: SettingsManualAppInstall | null;
  /** Everything this surface may apply in one click, or `null` when it may not. */
  targets: SettingsUpdateTargetSet | null;
  /** True while an operation is actively running (not a dormant staged record). */
  updating: boolean;
  /** Measured percent of the step currently running, when one is measured. */
  percent: number | null;
  /** The raw UI phase of the running step, kept for diagnostics (`data-phase`). */
  phase: string | null;
  canCancel: boolean;
  lastError: string | null;
}

export interface SettingsManualAppInstall {
  command: string;
  download: { asset: string; url: string } | null;
}

/** What the menubar renders: nothing, an offer, live work, or a failure to look at. */
export type ProductUpdateIndicatorState = "hidden" | "available" | "updating" | "failed";

const HOLDER_SURFACE_LABEL = (locale: Locale): Record<SettingsUpdateHolder["surface"], string> => ({
  get cli() {
    return m.settings_forms_the_command_line({}, { locale });
  },
  daemon: "CompozyOS",
  get web() {
    return m.settings_forms_another_browser_window({}, { locale });
  },
  get shell() {
    return m.settings_forms_the_desktop_app({}, { locale });
  },
});

export function settingsUpdateHolderLabel(
  holder: SettingsUpdateHolder,
  locale: Locale = getLocale()
): string {
  return HOLDER_SURFACE_LABEL(locale)[holder.surface];
}

/**
 * The upgrade the user must run by hand, if any. Only a runtime this surface
 * cannot update owes one: a managed install with a newer release, or an install
 * method that cannot self-update. A self-updating runtime's "Run `compozy update`"
 * is what the Update button already does, so it never shows here. The manual
 * path stays visible even when another part can update itself from here.
 */
function manualRecommendation(snapshot: SettingsUpdateStatus): string | null {
  const runtime = snapshot.runtime;
  const manual = runtime.managed
    ? runtime.status === "available"
    : runtime.status === "unsupported";
  return manual ? text(runtime.recommendation) : null;
}

/**
 * The package command that replaces a failed in-app desktop install. Only deb and pacman
 * installs have one; rpm and unknown installs keep the release link alone. The asset URL is
 * the recorded release's download path, so commands and names stay verbatim in every locale.
 */
function manualAppInstall(snapshot: SettingsUpdateStatus): SettingsManualAppInstall | null {
  const app = snapshot.app;
  if (app?.status !== "failed") return null;
  // A deferred restart already installed the package; it needs a restart, not a command. The
  // journal carries the English catalog text.
  if (app.last_error === desktopUpdate.desktop_update_restart_deferred({}, { locale: "en" })) {
    return null;
  }
  const version = text(app.latest_version)?.replace(/^v/u, "");
  const releases = text(app.release_url)?.replace(/\/releases\/tag\/[^/]+$/u, "/releases/download");
  if (!version || !releases?.endsWith("/releases/download")) return null;
  const url = (asset: string) => `${releases}/v${version}/${asset}`;
  switch (app.package_type) {
    case "deb": {
      const asset = `CompozyOS-${version}-linux-x64.deb`;
      return { command: `sudo apt install ./${asset}`, download: { asset, url: url(asset) } };
    }
    case "pacman":
      return {
        command: `sudo pacman -U ${url(`CompozyOS-${version}-linux-x64.pacman`)}`,
        download: null,
      };
    default:
      return null;
  }
}

function text(value: string | undefined | null): string | null {
  const trimmed = value?.trim();
  return trimmed ? trimmed : null;
}

function liveTrack(tracks: SettingsUpdateTrackView[]): SettingsUpdateTrackView | null {
  return tracks.find(track => track.status === "applying" || track.status === "accepted") ?? null;
}

/** The first track still behind the product version; it owns the version and release on offer. */
function pendingTrack(
  tracks: SettingsUpdateTrackView[],
  currentVersion: string
): SettingsUpdateTrackView | null {
  for (const track of tracks) {
    if (track.status === "up-to-date" || track.status === "unsupported") continue;
    if (track.latestVersion && track.latestVersion !== currentVersion) return track;
  }
  return null;
}

function productStatus(
  snapshot: SettingsUpdateStatus,
  targets: SettingsUpdateTargetSet | null
): SettingsUpdateStatusKind {
  if (targets?.some(target => target === "app") && snapshot.app?.status === "failed")
    return "failed";
  // Something applicable is the user's next step even when another track
  // reports a settled or failed outcome; the footnotes keep that history.
  if (targets) return "available";
  return snapshot.aggregate;
}

function productDescription(
  input: {
    status: SettingsUpdateStatusKind;
    snapshot: SettingsUpdateStatus;
    tracks: SettingsUpdateTrackView[];
    targets: SettingsUpdateTargetSet | null;
    recommendation: string | null;
    manualApp: boolean;
  },
  locale: Locale = getLocale()
): string | null {
  const { status, snapshot, tracks } = input;
  switch (status) {
    case "available":
      if (!input.recommendation) return null;
      return input.targets
        ? m.settings_forms_update_installs_what_it_can_here_do_the({}, { locale })
        : m.settings_forms_update_with_your_package_manager_to_get_the({}, { locale });
    case "staged":
      return m.settings_forms_the_update_finishes_the_next_time_you_open({}, { locale });
    case "blocked": {
      const holder = snapshot.operation?.holder;
      return holder
        ? m.settings_forms_an_update_is_already_running_from_settings_update(
            {
              settings_update_holder_label: String(settingsUpdateHolderLabel(holder, locale)),
            },
            { locale }
          )
        : m.settings_forms_an_update_is_already_running({}, { locale });
    }
    case "failed": {
      if (input.manualApp) {
        return m.settings_forms_the_update_didnt_finish_install_manually({}, { locale });
      }
      const restored = tracks.find(track => track.restoredVersion)?.restoredVersion;
      return restored
        ? m.settings_forms_the_update_didnt_finish_so_compozyos_went_back({ restored }, { locale })
        : m.settings_forms_the_update_didnt_finish({}, { locale });
    }
    default:
      // An install this surface cannot update (unsupported platform, managed
      // runtime) still owes the user its manual path.
      return input.recommendation
        ? m.settings_forms_update_this_install_manually_with({}, { locale })
        : null;
  }
}

/** Folds the daemon's per-track snapshot into the one update the user sees. */
export function settingsProductUpdate(
  snapshot: SettingsUpdateStatus,
  locale: Locale = getLocale()
): SettingsProductUpdateView {
  const tracks = settingsUpdateTracks(snapshot, locale);
  const targets = settingsUpdateApplicableTargets(tracks);
  const status = productStatus(snapshot, targets);
  const currentVersion = snapshot.runtime.current_version;
  const live = liveTrack(tracks);
  const pending = pendingTrack(tracks, currentVersion);
  const recommendation = manualRecommendation(snapshot);
  const appInstall = manualAppInstall(snapshot);
  const operation = snapshot.operation ?? null;

  return {
    status,
    tone: settingsUpdateStatusTone(status),
    statusLabel: settingsUpdateStatusLabel(status, locale),
    currentVersion,
    latestVersion: pending?.latestVersion ?? null,
    // The release link belongs to the version on offer, not to a track that is already current.
    releaseUrl: pending?.releaseUrl ?? tracks.find(track => track.releaseUrl)?.releaseUrl ?? null,
    description: productDescription(
      { status, snapshot, tracks, targets, recommendation, manualApp: appInstall !== null },
      locale
    ),
    recommendation,
    appInstall,
    targets,
    updating: operation !== null && (operation.holder !== null || live !== null),
    percent: live?.progress?.percent ?? null,
    phase: live?.progress?.phase ?? null,
    canCancel: tracks.some(track => track.canCancel),
    lastError: tracks.find(track => track.lastError)?.lastError ?? null,
  };
}

/**
 * The menubar's state for one snapshot. `applying` covers the moment between the
 * click and the daemon journaling the operation, so the control never flickers
 * back to an offer while the request is still in flight.
 */
export function settingsUpdateIndicatorState(
  snapshot: SettingsUpdateStatus | undefined,
  applying: boolean,
  locale: Locale = getLocale()
): ProductUpdateIndicatorState {
  if (applying) return "updating";
  if (!snapshot) return "hidden";
  const product = settingsProductUpdate(snapshot, locale);
  if (product.updating) return "updating";
  if (product.status === "available") return "available";
  if (product.status === "failed") return "failed";
  return "hidden";
}
