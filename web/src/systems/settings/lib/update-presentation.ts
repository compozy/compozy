import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import type { PillTone } from "@compozy/ui";

import type {
  SettingsUpdateOperation,
  SettingsUpdateStatus,
  SettingsUpdateStatusKind,
  SettingsUpdateTarget,
  SettingsUpdateTargetSet,
} from "../types";
import { localizedAppUpdateTrack } from "./update-app-messages";
import { updatePhasePercent, updateUiPhase, type UpdateUiPhase } from "./update-phase-map";

export type SettingsUpdateView =
  | { kind: "checking" }
  | { kind: "error"; message: string }
  | { kind: "unavailable"; message: string }
  | { kind: "snapshot"; snapshot: SettingsUpdateStatus; refreshError: string | null };

/**
 * Live progress for the one track an operation is currently acting on. Present
 * only when the journaled phase has a measurable UI edge, so the phase is always
 * a real one — an unmapped phase yields no progress at all rather than a blank.
 */
export interface SettingsUpdateProgress {
  phase: UpdateUiPhase;
  /** `null` when the phase reports no measurable percent. */
  percent: number | null;
}

/** One track's render model. Every field is daemon truth or `null` (SD-007). */
export interface SettingsUpdateTrackView {
  id: SettingsUpdateTarget;
  label: string;
  status: SettingsUpdateStatusKind;
  tone: PillTone;
  statusLabel: string;
  currentVersion: string;
  latestVersion: string | null;
  releaseUrl: string | null;
  /** Managed installs only: the exact upgrade command, shown verbatim. */
  recommendation: string | null;
  /** Set when the last apply rolled back to this version. */
  restoredVersion: string | null;
  message: string;
  /**
   * The daemon message, or `null` when it would only restate the version and
   * pill — a settled or plainly offered track says everything in its own lane.
   */
  description: string | null;
  lastError: string | null;
  /** False ⇒ the apply affordance is absent from the DOM, never disabled. */
  canApply: boolean;
  /** True only on the track holding a dormant operation this surface may cancel. */
  canCancel: boolean;
  progress: SettingsUpdateProgress | null;
}

const STATUS_TONES: Record<SettingsUpdateStatusKind, PillTone> = {
  "up-to-date": "success",
  updated: "success",
  available: "info",
  accepted: "info",
  applying: "info",
  staged: "info",
  blocked: "warning",
  failed: "destructive",
  unsupported: "neutral",
  canceled: "neutral",
};

const STATUS_LABELS = (locale: Locale): Record<SettingsUpdateStatusKind, string> => ({
  get "up-to-date"() {
    return m.settings_forms_up_to_date({}, { locale });
  },
  get updated() {
    return m.settings_forms_updated_9({}, { locale });
  },
  get available() {
    return m.settings_forms_update_available({}, { locale });
  },
  get accepted() {
    return m.settings_forms_starting_9({}, { locale });
  },
  get applying() {
    return m.settings_forms_updating({}, { locale });
  },
  get staged() {
    return m.settings_forms_staged({}, { locale });
  },
  get blocked() {
    return m.settings_forms_blocked({}, { locale });
  },
  get failed() {
    return m.settings_forms_update_failed({}, { locale });
  },
  get unsupported() {
    return m.settings_forms_unsupported({}, { locale });
  },
  get canceled() {
    return m.settings_forms_canceled({}, { locale });
  },
});

export function settingsUpdateStatusTone(status: SettingsUpdateStatusKind): PillTone {
  return STATUS_TONES[status];
}

export function settingsUpdateStatusLabel(
  status: SettingsUpdateStatusKind,
  locale: Locale = getLocale()
): string {
  return STATUS_LABELS(locale)[status];
}

function updateErrorMessage(error: unknown, locale: Locale = getLocale()): string {
  return error instanceof Error
    ? error.message
    : m.settings_forms_update_check_failed({}, { locale });
}

function text(value: string | undefined | null): string | null {
  const trimmed = value?.trim();
  return trimmed ? trimmed : null;
}

export function settingsUpdateView(
  input: {
    isLoading: boolean;
    isError: boolean;
    error: unknown;
    data?: SettingsUpdateStatus;
  },
  locale: Locale = getLocale()
): SettingsUpdateView {
  if (input.data) {
    return {
      kind: "snapshot",
      snapshot: input.data,
      refreshError: input.isError ? updateErrorMessage(input.error, locale) : null,
    };
  }
  if (input.isLoading) return { kind: "checking" };
  if (input.isError) {
    return { kind: "error", message: updateErrorMessage(input.error, locale) };
  }
  return {
    kind: "unavailable",
    message: m.settings_forms_update_status_is_unavailable({}, { locale }),
  };
}

/**
 * Live progress belongs to a track only while that track is itself mid-flight.
 *
 * A `blocked` track is not being updated — it is being refused, and the operation
 * whose phase the payload reports belongs to whoever holds the lease. Showing
 * their download against our refused request would claim work we are not doing.
 * A dormant record (a staged app) reports a phase with no measurable edge, so it
 * keeps its status pill instead.
 */
function trackProgress(
  operation: SettingsUpdateOperation | null,
  target: SettingsUpdateTarget,
  status: SettingsUpdateStatusKind
): SettingsUpdateProgress | null {
  if (!operation) return null;
  if (operation.active_target !== target) return null;
  if (status !== "applying" && status !== "accepted") return null;
  const phase = updateUiPhase(target, operation.phase, operation.percent);
  if (!phase) return null;
  return { phase, percent: updatePhasePercent(operation.percent) };
}

/**
 * Whether this track can be applied from here.
 *
 * Requires something to apply, a self-applicable install, and a free update
 * channel — acquisition is single-flight per home, so a live operation makes
 * apply impossible rather than merely inadvisable. Managed installs recommend
 * and never mutate, so they never qualify. A settled app failure can retry:
 * PlanOperation refreshes and revalidates the release before acquiring it.
 * Runtime rollback failures still require a fresh available state.
 */
function canApplyTrack(input: {
  target: SettingsUpdateTarget;
  status: SettingsUpdateStatusKind;
  managed: boolean;
  operation: SettingsUpdateOperation | null;
  latestVersion: string | null;
}): boolean {
  if (input.managed || input.operation !== null || input.latestVersion === null) return false;
  return input.status === "available" || (input.target === "app" && input.status === "failed");
}

function dormantOperationTarget(
  operation: SettingsUpdateOperation | null
): SettingsUpdateTarget | null {
  if (!operation || operation.holder !== null) return null;
  if (operation.waiting === "waiting-for-app" && operation.targets.includes("app")) return "app";
  return null;
}

/** The dormant operation, if any, belongs to exactly one waiting target. */
function canCancelTrack(
  operation: SettingsUpdateOperation | null,
  target: SettingsUpdateTarget
): boolean {
  return dormantOperationTarget(operation) === target;
}

/**
 * The message earns a row description only where it adds truth. A settled track,
 * or one plainly offering an update this surface can apply, already says
 * everything through its version lane and pill; repeating it there would be prose
 * for its own sake.
 */
function trackDescription(input: {
  status: SettingsUpdateStatusKind;
  canApply: boolean;
  message: string;
}): string | null {
  if (input.status === "up-to-date") return null;
  if (input.status === "available" && input.canApply) return null;
  return text(input.message);
}

interface SettingsUpdateTrackSource {
  status: SettingsUpdateStatusKind;
  current_version: string;
  latest_version?: string;
  release_url?: string;
  message: string;
  last_error?: string;
}

function buildTrackView(
  input: {
    id: SettingsUpdateTarget;
    label: string;
    source: SettingsUpdateTrackSource;
    managed: boolean;
    recommendation: string | null;
    restoredVersion: string | null;
    operation: SettingsUpdateOperation | null;
  },
  locale: Locale = getLocale()
): SettingsUpdateTrackView {
  const latestVersion = text(input.source.latest_version);
  const canApply = canApplyTrack({
    target: input.id,
    status: input.source.status,
    managed: input.managed,
    operation: input.operation,
    latestVersion,
  });

  return {
    id: input.id,
    label: input.label,
    status: input.source.status,
    tone: settingsUpdateStatusTone(input.source.status),
    statusLabel: settingsUpdateStatusLabel(input.source.status, locale),
    currentVersion: input.source.current_version,
    latestVersion,
    releaseUrl: text(input.source.release_url),
    recommendation: input.recommendation,
    restoredVersion: input.restoredVersion,
    message: input.source.message,
    description: trackDescription({
      status: input.source.status,
      canApply,
      message: input.source.message,
    }),
    lastError: text(input.source.last_error),
    canApply,
    canCancel: canCancelTrack(input.operation, input.id),
    progress: trackProgress(input.operation, input.id, input.source.status),
  };
}

/**
 * Ordered track render models. The runtime track always exists; the app track
 * exists exactly when a desktop app is installed on this host, so an absent app
 * yields a single-track section rather than an empty row.
 */
export function settingsUpdateTracks(
  snapshot: SettingsUpdateStatus,
  locale: Locale = getLocale()
): SettingsUpdateTrackView[] {
  const operation = snapshot.operation ?? null;
  const runtime = snapshot.runtime;
  const tracks: SettingsUpdateTrackView[] = [
    buildTrackView(
      {
        id: "runtime",
        label: m.settings_forms_runtime({}, { locale }),
        source: runtime,
        managed: runtime.managed,
        recommendation: text(runtime.recommendation),
        restoredVersion: text(runtime.restored_version),
        operation,
      },
      locale
    ),
  ];
  const app = snapshot.app;
  if (app) {
    tracks.push(
      buildTrackView(
        {
          id: "app",
          label: m.settings_forms_app({}, { locale }),
          source: localizedAppUpdateTrack(app, locale),
          managed: false,
          recommendation: null,
          restoredVersion: null,
          operation,
        },
        locale
      )
    );
  }
  return tracks;
}

/** The ordered targets this surface may apply in one durable operation. */
export function settingsUpdateApplicableTargets(
  tracks: readonly Pick<SettingsUpdateTrackView, "id" | "canApply">[]
): SettingsUpdateTargetSet | null {
  let runtime = false;
  let app = false;
  for (const track of tracks) {
    if (!track.canApply) continue;
    if (track.id === "runtime") runtime = true;
    if (track.id === "app") app = true;
  }
  if (runtime && app) return ["runtime", "app"];
  if (runtime) return ["runtime"];
  if (app) return ["app"];
  return null;
}
