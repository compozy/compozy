import {
  type CompozyPermissionData,
  type DecisionAgent,
  decisionAgent,
  normalizePermissionDecision,
  permissionCancellationStatus,
  type PermissionRequest,
  reachQuestion,
  type ReachPlace,
  toPermissionRequest,
} from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { Check, RotateCcw, X } from "@compozy/ui/icons";

import { Receipt, Time } from "@compozy/ui";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import type { PermissionDecision } from "../adapters/session-api";
import { useReachPlace } from "../hooks/use-reach-place";
import { useSessionRuntimeRenderContext } from "../hooks/use-session-runtime-render-context";
import {
  permissionExpiredReceiptCopy,
  permissionReceiptCopy,
} from "../lib/permission-receipt-copy";
import {
  interactionExpiredByRestart,
  permissionDecisionActor,
  permissionDecisionResolver,
  permissionOccurrenceKey,
  type PermissionDecisionActor,
} from "../lib/session-pending-interactions";
import type { SessionInteractionRecord } from "../types";
import { PermissionWaitingLine } from "./permission-waiting-line";

export interface PermissionReceiptProps {
  permission: PermissionRequest;
  decision: PermissionDecision;
  /**
   * Who settled the ask, from the daemon's resolved interaction row. Defaults to
   * `unknown`, which names nobody: the transcript part alone never proves an actor.
   */
  actor?: PermissionDecisionActor;
  /** The names behind the actor `agent`. Null keeps the words "another agent". */
  agent?: DecisionAgent | null;
  paired?: boolean;
  /** The name of the place in a reach question. */
  place?: string | null;
  askedAt?: string;
}

/**
 * One-line decision record: outcome glyph + sentence + mono subject. Allowed
 * decisions leave a receipt too — a durable audit line, not just rejections.
 */
export function PermissionReceipt({
  permission,
  decision,
  actor = "unknown",
  agent,
  paired,
  place,
  askedAt,
}: PermissionReceiptProps) {
  const locale = useLocale();

  const copy = permissionReceiptCopy(permission, decision, actor, locale, paired, place, agent);
  return (
    <Receipt
      tone={copy.tone}
      icon={copy.tone === "allowed" ? <Check strokeWidth={2} /> : <X strokeWidth={2} />}
      data-testid={
        copy.tone === "allowed" ? "permission-allowed-receipt" : "permission-rejected-notice"
      }
      data-decision={decision}
      data-actor={actor}
    >
      {copy.prefix}
      {copy.subject ? (
        <>
          {copy.join}
          <code>{copy.subject}</code>
        </>
      ) : null}
      {copy.suffix}
      {askedAt ? (
        <>
          {" "}
          · <Time iso={askedAt} />
        </>
      ) : null}
    </Receipt>
  );
}

export interface PermissionExpiredReceiptProps {
  paired?: boolean;
  /** The name of the place in a reach question. */
  place?: string | null;
  permission: PermissionRequest;
  interaction: Pick<SessionInteractionRecord, "status" | "resolution" | "resolved_by">;
  askedAt?: string;
}

/**
 * Receipt for an ask settled without a decision, from its canonical event or durable row. Neutral tone — nobody
 * decided, nothing was refused. The restart is named only when the row's resolution is
 * `failed-by-restart`; any other canceled row reads as a plain cancellation.
 */
export function PermissionExpiredReceipt({
  permission,
  interaction,
  paired,
  place,
  askedAt,
}: PermissionExpiredReceiptProps) {
  const locale = useLocale();

  const cause = interactionExpiredByRestart(interaction)
    ? "restart"
    : interaction.status === "timed_out"
      ? "expired"
      : "canceled";
  const copy = permissionExpiredReceiptCopy(permission, cause, locale, paired, place);
  return (
    <Receipt
      tone="neutral"
      icon={cause === "restart" ? <RotateCcw /> : <X />}
      data-testid="permission-expired-receipt"
      data-cause={cause}
      data-resolution={interaction.resolution}
      data-resolved-by={interaction.resolved_by}
    >
      {copy.prefix}
      {copy.subject ? <code>{copy.subject}</code> : null}
      {copy.suffix}
      {askedAt ? (
        <>
          {" "}
          {m.transcript_cards_asked({}, { locale })} <Time iso={askedAt} />
        </>
      ) : null}
    </Receipt>
  );
}

/**
 * Transcript record for a permission data part. Pending terminal asks leave an
 * honest waiting line here; the composer dock still owns the buttons. Generic
 * pending asks stay dock-only so the transcript does not double the ask. An ask
 * the daemon already settled without a decision (canceled — at a restart or
 * otherwise) is never "waiting": it renders the receipt from the durable
 * interaction row instead. A recorded decision names its actor only from the
 * daemon's resolved row; without one the receipt stays neutral.
 */
export function PermissionDataPart({ data, paired }: PermissionDataPartProps) {
  const reach = reachQuestion(toPermissionRequest(data));
  return reach ? (
    <ReachPermissionRecord data={data} paired={paired} reachPlace={reach.place} />
  ) : (
    <PermissionRecord data={data} paired={paired} />
  );
}

interface PermissionDataPartProps {
  data: CompozyPermissionData;
  paired?: boolean;
}

/** Only a reach question reads the names of the projects, profiles and computers. */
function ReachPermissionRecord({
  data,
  paired,
  reachPlace,
}: PermissionDataPartProps & { reachPlace: ReachPlace }) {
  const place = useReachPlace(reachPlace, useCurrentComputerId());
  return <PermissionRecord data={data} paired={paired} place={place} />;
}

function PermissionRecord({
  data,
  paired,
  place,
}: PermissionDataPartProps & { place?: string | null }) {
  const renderContext = useSessionRuntimeRenderContext();
  const expiredInteractions = renderContext?.expiredInteractions;
  const permission = toPermissionRequest(data);
  const decision = normalizePermissionDecision(data.decision);
  if (decision !== null) {
    const row = renderContext?.resolvedInteractions.get(data.request_id);
    const actor = permissionDecisionActor(row, data.resolved_by, data.original_denial_actor);
    return (
      <PermissionReceipt
        actor={actor}
        agent={decisionAgent(permissionDecisionResolver(row, data.resolver, data.resolved_by))}
        paired={paired}
        place={place}
        askedAt={data.timestamp}
        decision={decision}
        permission={permission}
      />
    );
  }
  const canceledStatus = permissionCancellationStatus(data);
  if (canceledStatus !== null) {
    // A cancellation timestamp identifies the resolution, not the original ask.
    return (
      <PermissionExpiredReceipt
        paired={paired}
        place={place}
        permission={permission}
        interaction={{
          status: canceledStatus,
          resolution: "",
          resolved_by: data.resolved_by,
        }}
      />
    );
  }
  const expired = expiredInteractions?.get(permissionOccurrenceKey(permission));
  if (expired) {
    return (
      <PermissionExpiredReceipt
        paired={paired}
        place={place}
        askedAt={data.timestamp}
        interaction={expired}
        permission={permission}
      />
    );
  }
  return <PermissionWaitingLine askedAt={data.timestamp} permission={permission} />;
}
