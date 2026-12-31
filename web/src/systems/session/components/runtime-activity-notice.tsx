import type { AgentEventPayload, RuntimeActivityPayload } from "@compozy/client-core";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { Activity, AlertCircle, AlertTriangle, Info, ListX, ScrollText } from "@compozy/ui/icons";

import { formatDuration as formatCanonicalDuration, Marker, MarkerMeta } from "@compozy/ui";

import { getToolLabel, resolveRegisteredToolName } from "../lib/tool-labels";
import { steerMarkerView } from "../lib/steer-marker";
import { quotaMarkerView } from "../lib/session-quota-marker";
import { QuotaMarkerNotice } from "./quota-marker-notice";
import { SteerMarkerRow } from "./steer-marker-notice";
import { providerErrorView } from "../lib/provider-error";
import { sessionErrorView } from "../lib/session-error-view";
import { ClusterCount } from "./marker-cluster-count";
import { ProviderErrorNotice } from "./provider-error-notice";
import type { TranscriptMarkerPayload } from "../types";
import { isMCPReloadEventData, parseMCPReloadEvent } from "../lib/session-mcp-reload-event";
import { SessionMCPReloadMarker } from "./session-mcp-reload-marker";
import { isSessionMoveMarker } from "../lib/session-move-arrival";
import { SessionMoveMarker } from "./session-move-marker";
import {
  isOperationalStatusEvent,
  isQueueFailureMarker,
  isQueueRemovalMarker,
  isRuntimeActivityEvent,
  isSessionErrorEvent,
  isSilentTranscriptMarker,
  isTranscriptMarkerEvent,
  markerFromEvent,
} from "@/systems/session/lib/runtime-activity-notice";

function formatDuration(seconds: number | undefined): string | null {
  if (typeof seconds !== "number" || !Number.isFinite(seconds) || seconds < 0) {
    return null;
  }
  return formatCanonicalDuration(Math.floor(seconds) * 1_000);
}

function humanizeKind(kind: string | undefined): string | null {
  const normalized = kind?.trim();
  if (!normalized) {
    return null;
  }
  return normalized.replaceAll("_", " ");
}

function describeActivity(activity: RuntimeActivityPayload | undefined, locale: Locale): string {
  if (!activity) {
    return m.transcript_waiting_for_the_agent({}, { locale });
  }

  const tool = activity.current_tool?.trim();
  if (tool) {
    return getToolLabel(resolveRegisteredToolName(tool), "active", locale);
  }

  if (activity.last_activity_detail?.trim()) {
    return activity.last_activity_detail.trim();
  }

  return humanizeKind(activity.last_activity_kind) ?? m.transcript_agent_activity({}, { locale });
}

// One plain duration: how long the agent has been at it. Idle time is a
// diagnostic the status row already owns.
function activityMeta(activity: RuntimeActivityPayload | undefined, locale: Locale): string | null {
  const elapsed = formatDuration(activity?.elapsed_seconds);
  return elapsed ? m.transcript_for_elapsed({ elapsed }, { locale }) : null;
}

function markerTone(marker: TranscriptMarkerPayload | null) {
  const kind = marker?.kind ?? "";
  if (kind.includes("failure") || kind.includes("interrupted")) {
    return "destructive" as const;
  }
  if (kind.includes("timeout")) {
    // The daemon's timeout marker names its evidence: a failure kind earns
    // danger; a supervisor stop (no failure kind, `stop_reason: timeout`) is
    // a warning — the session stopped, nothing broke.
    const failureKind = marker?.evidence?.failure_kind;
    const supervised = marker?.evidence?.stop_reason === "timeout" && failureKind === "";
    return supervised ? ("warning" as const) : ("destructive" as const);
  }
  if (kind.includes("recovered") || kind.includes("runtime_changed")) {
    return "info" as const;
  }
  return "warning" as const;
}

function markerLabel(marker: TranscriptMarkerPayload | null, event: AgentEventPayload): string {
  return marker?.kind || event.title || event.type;
}

const POST_STOP_MARKER = "transcript_marker.post_stop";
const QUEUE_CLEARED_MARKER = "transcript_marker.queue_cleared";
const TOOLS_UNAVAILABLE_MARKER = "transcript_marker.tools_unavailable";

function evidenceString(marker: TranscriptMarkerPayload, key: string): string | null {
  const value = marker.evidence?.[key];
  return typeof value === "string" && value.trim().length > 0 ? value.trim() : null;
}

/** Who cleared the queue, from the marker's actor evidence: the operator reads as "You". */
function queueClearActor(marker: TranscriptMarkerPayload, locale: Locale): string {
  const kind = evidenceString(marker, "actor_kind");
  const id = evidenceString(marker, "actor_id");
  if (kind === null || kind === "user" || kind === "human") return m.transcript_you({}, { locale });
  return id ? `${kind} ${id}` : kind;
}

// One entry removed by an explicit clear (ADR-003): neutral — nothing failed,
// the operator (or another actor) asked for it. One marker per entry, so the
// cluster count says how many left together.
function QueueClearedMarkerNotice({
  marker,
  count,
}: {
  marker: TranscriptMarkerPayload;
  count: number;
}) {
  const locale = useLocale();

  return (
    <Marker
      role="status"
      data-testid="transcript-marker-notice"
      data-marker-tone="neutral"
      tone="neutral"
      icon={<ListX />}
    >
      <span data-testid="transcript-marker-summary">
        <b>
          {queueClearActor(marker, locale)} {m.transcript_cleared_the_queue({}, { locale })}
        </b>{" "}
        {m.transcript_a_queued_follow_up_was_removed({}, { locale })}
      </span>{" "}
      <ClusterCount count={count} />
    </Marker>
  );
}

// Late provider output after a verified stop: the daemon discards the event's
// content and keeps only this marker, one per turn. Neutral — nothing failed and
// the turn is not resurrected — the sentence names the consequence without
// promising recoverable output; the raw kind stays off screen in `data-marker-kind`.
function PostStopMarkerNotice({ label, count }: { label: string; count: number }) {
  const locale = useLocale();

  return (
    <Marker
      role="status"
      data-testid="transcript-marker-notice"
      data-marker-kind={label}
      data-marker-tone="neutral"
      tone="neutral"
      icon={<ScrollText />}
    >
      <span data-testid="transcript-marker-summary">
        <b>{m.transcript_the_agent_sent_more_output_after_you_stopped({}, { locale })}</b>{" "}
        {m.transcript_discarded_the_reply_was_not_changed({}, { locale })}
      </span>{" "}
      <ClusterCount count={count} />
    </Marker>
  );
}

/** A session-level failure: the provider-shaped notice when the daemon named one, else the generic marker. */
function SessionErrorNotice({ event, count }: { event: AgentEventPayload; count: number }) {
  const locale = useLocale();

  const provider = providerErrorView(event, locale);
  if (provider) {
    return <ProviderErrorNotice view={provider} count={count} />;
  }
  const failureKind = event.failure?.kind?.trim();
  const { title, description } = sessionErrorView(event, locale);

  return (
    <Marker
      role="alert"
      data-testid="session-error-notice"
      data-failure-kind={failureKind || undefined}
      tone="destructive"
      icon={<AlertCircle />}
    >
      <b>{title}</b> — <span data-testid="session-error-detail">{description}</span>
      <ClusterCount count={count} />
    </Marker>
  );
}

function queueFailureLabel(code: unknown, locale: Locale): string {
  switch (code) {
    case "provider_unavailable":
      return m.transcript_queue_failure_provider({}, { locale });
    case "timeout":
      return m.transcript_queue_failure_timeout({}, { locale });
    case "canceled":
      return m.transcript_queue_failure_canceled({}, { locale });
    case "invalid_input":
      return m.transcript_queue_failure_input({}, { locale });
    default:
      return m.transcript_queue_failure_dispatch({}, { locale });
  }
}

function QueueFailureMarkerNotice({
  marker,
  count,
}: {
  marker: TranscriptMarkerPayload;
  count: number;
}) {
  const locale = useLocale();
  const text = marker.evidence?.authored_text;
  const title = queueFailureLabel(marker.evidence?.failure_code, locale);
  return (
    <Marker
      role="alert"
      data-testid="transcript-marker-notice"
      tone="warning"
      icon={<AlertTriangle />}
    >
      <span data-testid="transcript-marker-summary">
        <b>{title}</b>
        {typeof text === "string" && text ? ` ${text}` : null}
      </span>
      <ClusterCount count={count} />
    </Marker>
  );
}

/** A transcript marker: operational prompt kinds stay silent, post-stop discards read neutral, the rest by tone. */
function TranscriptMarkerNotice({ event, count }: { event: AgentEventPayload; count: number }) {
  const locale = useLocale();

  const marker = markerFromEvent(event);
  // A steer, a superseded steer, or a queued prompt reaching the turn is the
  // one lifecycle line the transcript keeps (VC-07); other acknowledgements
  // are already represented by the input state.
  const steer = marker ? steerMarkerView(marker, locale) : null;
  if (steer) {
    return <SteerMarkerRow event={event} view={steer} count={count} />;
  }
  if (marker && isQueueFailureMarker(marker)) {
    return <QueueFailureMarkerNotice marker={marker} count={count} />;
  }
  if (isQueueRemovalMarker(marker)) {
    return (
      <Marker role="status" data-testid="transcript-marker-notice" tone="neutral" icon={<ListX />}>
        <span data-testid="transcript-marker-summary">
          <b>{m.transcript_you_removed_a_queued_follow_up({}, { locale })}</b>
        </span>
        <ClusterCount count={count} />
      </Marker>
    );
  }
  if (isSilentTranscriptMarker(event, locale)) {
    return null;
  }
  const quota = quotaMarkerView(marker);
  if (quota) return <QuotaMarkerNotice view={quota} />;
  if (marker && isSessionMoveMarker(marker.kind, marker.summary)) {
    return <SessionMoveMarker kind={marker.kind} summary={marker.summary ?? ""} />;
  }
  if (marker?.kind === POST_STOP_MARKER) {
    return <PostStopMarkerNotice label={markerLabel(marker, event)} count={count} />;
  }
  if (marker?.kind === QUEUE_CLEARED_MARKER) {
    return <QueueClearedMarkerNotice marker={marker} count={count} />;
  }
  return <DefaultMarkerNotice marker={marker} event={event} count={count} />;
}

function DefaultMarkerNotice({
  marker,
  event,
  count,
}: {
  marker: TranscriptMarkerPayload | null;
  event: AgentEventPayload;
  count: number;
}) {
  const locale = useLocale();
  const tone = markerTone(marker);
  const Icon = tone === "info" ? Info : AlertTriangle;
  return (
    <Marker
      role={tone === "info" ? "status" : "alert"}
      data-testid="transcript-marker-notice"
      data-marker-kind={markerLabel(marker, event)}
      data-marker-tone={tone}
      tone={tone}
      icon={<Icon />}
    >
      <span data-testid="transcript-marker-summary">
        {marker?.kind === TOOLS_UNAVAILABLE_MARKER
          ? m.transcript_compozy_os_tools_did_not_load({}, { locale })
          : marker?.summary || event.text || m.transcript_agent_update({}, { locale })}
      </span>{" "}
      <ClusterCount count={count} />
    </Marker>
  );
}

/** Plain runtime activity: the event text leads when present, the derived detail stays for readers. */
function RuntimeActivityMarker({
  event,
  count,
  detail,
  meta,
}: {
  event: AgentEventPayload;
  count: number;
  detail: string;
  meta: string | null;
}) {
  const title = event.text?.trim() || detail;
  return (
    <Marker role="status" tone="neutral" data-testid="runtime-activity-notice" icon={<Activity />}>
      <b>{title}</b>
      {meta ? (
        <>
          {" · "}
          <MarkerMeta data-testid="runtime-activity-meta">{meta}</MarkerMeta>
        </>
      ) : null}
      {title !== detail ? (
        <>
          {" · "}
          <span data-testid="runtime-activity-detail">{detail}</span>
        </>
      ) : null}
      <ClusterCount count={count} />
    </Marker>
  );
}

/** Fallback copy for the daemon restart events when the event carries no text. */
const RESTART_FALLBACK_TEXT: ReadonlyMap<
  string,
  typeof m.transcript_interrupted_by_compozy_os_restart
> = new Map([
  ["session.restart_interrupted", m.transcript_interrupted_by_compozy_os_restart],
  ["session.restart_resumed", m.transcript_resumed_after_compozy_os_restart],
  ["session.restart_skipped", m.transcript_automatic_continuation_paused_review_this_session],
]);

/**
 * Runtime events as one-line markers — the calm replacement for the old tinted
 * Alert cards. Tone lives in the 12px glyph; raw kind strings never reach the
 * screen (they ride on `data-marker-kind` / `data-failure-kind` for
 * diagnostics); consecutive same-kind events arrive pre-clustered with a ×N
 * count.
 */
export function RuntimeActivityNotice({
  event,
  count = 1,
}: {
  event: AgentEventPayload;
  count?: number;
}) {
  const locale = useLocale();

  if (isMCPReloadEventData(event)) {
    const reload = parseMCPReloadEvent(event);
    return reload ? <SessionMCPReloadMarker reload={reload} /> : null;
  }
  const restartText = RESTART_FALLBACK_TEXT.get(event.type)?.({}, { locale });
  if (restartText !== undefined) {
    return (
      <Marker role="status" tone="neutral" icon={<Info />}>
        {event.text?.trim() || restartText}
      </Marker>
    );
  }
  if (isSessionErrorEvent(event)) {
    return <SessionErrorNotice event={event} count={count} />;
  }
  if (isTranscriptMarkerEvent(event)) {
    return <TranscriptMarkerNotice event={event} count={count} />;
  }
  if (isOperationalStatusEvent(event) || !isRuntimeActivityEvent(event)) {
    return null;
  }

  const activity = event.runtime;
  const detail = describeActivity(activity, locale);
  const meta = activityMeta(activity, locale);
  if (event.type !== "runtime_warning") {
    return <RuntimeActivityMarker event={event} count={count} detail={detail} meta={meta} />;
  }

  return (
    <RuntimeWarningMarker
      title={event.text?.trim() || m.transcript_warning({}, { locale })}
      count={count}
      detail={detail}
      meta={meta}
    />
  );
}

function RuntimeWarningMarker({
  title,
  count,
  detail,
  meta,
}: {
  title: string;
  count: number;
  detail: string;
  meta: string | null;
}) {
  return (
    <Marker
      role="alert"
      data-testid="runtime-activity-notice"
      data-marker-tone="warning"
      tone="warning"
      icon={<AlertTriangle />}
    >
      <b>{title}</b> — <span data-testid="runtime-activity-detail">{detail}</span>
      {meta ? (
        <>
          {" "}
          <MarkerMeta data-testid="runtime-activity-meta">{meta}</MarkerMeta>
        </>
      ) : null}
      <ClusterCount count={count} />
    </Marker>
  );
}
