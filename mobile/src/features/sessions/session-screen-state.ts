import {
  derivePendingPermissions,
  interactionBlocksAgent,
  pendingInteractions,
  type PendingInteraction,
  type PermissionRequest,
} from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";

import type { SessionScreenState } from "./session-screen";
import type { SessionSnapshot } from "./session-store";
import { transcriptRows } from "./transcript/transcript-model";

export interface SessionScreenModel {
  state: SessionScreenState;
  interactions: PendingInteraction[];
  permissions: PermissionRequest[];
}

/** Maps the open session to what its screen shows (US-013). */
export function sessionScreenModel(
  session: SessionSnapshot,
  locale: Locale,
  computerName?: string
): SessionScreenModel {
  const { stream, entries, summary, outgoing, loadingOlder } = session;
  const nothing = { interactions: [], permissions: [] };
  if (stream.availability.kind === "gone") return { state: { status: "gone" }, ...nothing };
  if (stream.availability.kind === "moved") {
    const { computerName: movedTo } = stream.availability;
    return { state: { status: "moved", computerName: movedTo }, ...nothing };
  }
  if (session.status !== "ready") return { state: { status: session.status }, ...nothing };

  const turnRunning = summary?.turn_running ?? false;
  const interactions = summary ? pendingInteractions(summary) : [];
  return {
    state: {
      status: "ready",
      rows: transcriptRows(entries, turnRunning, locale, computerName),
      outgoing,
      // A stopped session has no stream, and that is not a lost connection.
      connection: summary?.state === "stopped" ? "live" : stream.connection,
      loadingOlder,
      working: turnRunning && !interactions.some(interactionBlocksAgent),
    },
    interactions,
    permissions: derivePendingPermissions(
      entries.map(({ message }) => ({ content: message.parts }))
    ),
  };
}
