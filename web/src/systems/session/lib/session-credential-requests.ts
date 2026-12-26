import {
  decodeRequestSubject,
  type CredentialRequest,
  type CredentialRequestSubject,
  type DecisionFailure,
  type DecodedSubject,
  type SessionCredentialRequests,
} from "@/systems/credentials";

/** Why the last try did not approve. The request stays open. */
export type SessionCredentialNotice =
  | Exclude<DecisionFailure, { kind: "canceled" | "device" | "resolved" | "unknown" }>
  /** The system check failed, so nothing was sent. */
  | { kind: "unsent" };

export type SessionCredentialState =
  | { kind: "ready"; notice: SessionCredentialNotice | null }
  /** The system asks for the person. */
  | { kind: "checking" }
  | { kind: "sending"; decision: "approve" | "deny" }
  /** A decision was sent and no answer came. Only a read of the request ends this state. */
  | { kind: "unknown" }
  /** One line says how the request ended. */
  | { kind: "settled" }
  /** The line was read. The record stays until the daemon drops the request too. */
  | { kind: "left" };

/** One request as the dock shows it. */
export interface SessionCredentialItem {
  request: CredentialRequest;
  /** The bytes on the screen, which are the bytes that an approval signs. Null: unknown version. */
  subject: DecodedSubject<CredentialRequestSubject> | null;
  state: SessionCredentialState;
}

/** A read of one request by its ID: its data, or `gone` when the daemon has no such request. */
export type CredentialRequestRead = CredentialRequest | "gone";

const READY: SessionCredentialState = { kind: "ready", notice: null };

export function sessionCredentialIsOpen({ state }: SessionCredentialItem): boolean {
  return state.kind !== "settled" && state.kind !== "left";
}

function waitsForPerson(state: SessionCredentialState): boolean {
  return state.kind === "ready" || state.kind === "checking";
}

/** The closed request keeps the subject that it had while it was open. */
export function settledItem(
  item: SessionCredentialItem,
  closed: CredentialRequest
): SessionCredentialItem {
  return { ...item, request: closed, state: { kind: "settled" } };
}

/** The requests that only a read by ID can explain. */
export function unexplainedRequestIds(
  shown: readonly SessionCredentialItem[],
  list: SessionCredentialRequests | undefined
): string[] {
  const listed = new Set(
    [...(list?.requests ?? []), ...(list?.recent ?? [])].map(request => request.request_id)
  );
  return shown.flatMap(({ request, state }) => {
    if (state.kind === "unknown") return [request.request_id];
    return list && waitsForPerson(state) && !listed.has(request.request_id)
      ? [request.request_id]
      : [];
  });
}

/** One read of an item. Null removes it. The same object means that nothing changed. */
function syncItem(
  item: SessionCredentialItem,
  open: CredentialRequest | undefined,
  closed: CredentialRequest | undefined,
  read: CredentialRequestRead | undefined
): SessionCredentialItem | null {
  if (item.state.kind === "settled") return item;
  if (item.state.kind === "left") return open ? item : null;
  if (closed) return settledItem(item, closed);
  if (read && (item.state.kind === "unknown" || !open)) {
    if (read === "gone") return null;
    if (read.status !== "pending") return settledItem(item, read);
    if (item.state.kind === "unknown") return { ...item, state: READY };
  }
  // The time choices can change while the subject keeps its bytes.
  if (open && open !== item.request && item.state.kind === "ready")
    return { ...item, request: open, subject: decodeRequestSubject(open.subject) };
  return item;
}

/**
 * Joins what the dock shows with what the daemon says. A request leaves only with its result, so
 * one that is missing from both lists stays until a read by ID explains it. Returns the same array
 * when nothing changes.
 */
export function syncSessionCredentials(
  shown: readonly SessionCredentialItem[],
  list: SessionCredentialRequests | undefined,
  reads: ReadonlyMap<string, CredentialRequestRead>
): readonly SessionCredentialItem[] {
  const open = new Map(list?.requests.map(request => [request.request_id, request]));
  const recent = new Map(list?.recent.map(request => [request.request_id, request]));
  let changed = false;
  const next = shown.flatMap(item => {
    const id = item.request.request_id;
    const synced = syncItem(item, open.get(id), recent.get(id), reads.get(id));
    open.delete(id);
    if (synced !== item) changed = true;
    return synced ? [synced] : [];
  });
  for (const [id, request] of open) {
    if (recent.has(id)) continue;
    changed = true;
    next.push({ request, subject: decodeRequestSubject(request.subject), state: READY });
  }
  return changed ? next : shown;
}
