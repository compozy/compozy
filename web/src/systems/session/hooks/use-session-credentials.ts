import { useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  approveCredentialRequest,
  computerIsOffline,
  credentialKeysFor,
  credentialRequestOptions,
  CredentialsApiError,
  denyCredentialRequest,
  sentFailure,
  sessionCredentialRequestsOptions,
  signStatement,
  systemCheckFailure,
  useApprovalDevice,
  useCredentialSupport,
  type ApprovalScope,
  type CredentialRequest,
  type DecisionFailure,
} from "@/systems/credentials";

import { sessionDetailOptions } from "../lib/query-options";
import {
  settledItem,
  syncSessionCredentials,
  unexplainedRequestIds,
  type CredentialRequestRead,
  type SessionCredentialItem,
  type SessionCredentialState,
} from "../lib/session-credential-requests";
import { useComputerCatalogStreamLive } from "./use-session-catalog-streams";

export interface SessionCredentialScope {
  computerId: ComputerId;
  workspaceId: string;
  sessionId: string;
}

function requestRead({
  data,
  error,
}: {
  data: CredentialRequest | undefined;
  error: Error | null;
}): CredentialRequestRead | undefined {
  if (error instanceof CredentialsApiError && error.status === 404) return "gone";
  return error ? undefined : data;
}

/** Null when the request stays as it was, and only this device or the read must act. */
function stateAfter(failure: DecisionFailure): SessionCredentialState {
  switch (failure.kind) {
    case "canceled":
    case "device":
      return { kind: "ready", notice: null };
    case "unknown":
    case "resolved":
      return { kind: "unknown" };
    default:
      return { kind: "ready", notice: failure };
  }
}

/**
 * The credential requests of one session and its subagents, from the question to the line that says
 * how each one ended. A decision is sent once. When its answer is lost, the request is read again
 * and nothing is sent.
 */
export function useSessionCredentials(scope: SessionCredentialScope, enabled: boolean) {
  const { computerId, workspaceId, sessionId } = scope;
  const queryClient = useQueryClient();
  const supported = useCredentialSupport(computerId, enabled);
  const active = enabled && supported;
  const isLocal = !isRemoteComputerId(computerId);
  const session = useQuery({
    ...sessionDetailOptions(workspaceId, sessionId, computerId),
    enabled: active && workspaceId !== "" && isLocal,
  });
  // The stream of a linked computer does not wake these requests, so they keep the short interval.
  const streamLive = useComputerCatalogStreamLive(session.data?.profile_name, computerId);
  const streamCovered = isLocal && streamLive;
  const list = useQuery(
    sessionCredentialRequestsOptions(computerId, sessionId, { enabled: active, streamCovered })
  );
  const [shown, setShown] = useState<readonly SessionCredentialItem[]>([]);

  const readIds = unexplainedRequestIds(shown, list.data);
  const readResults = useQueries({
    queries: readIds.map(id => credentialRequestOptions(computerId, id, active)),
  });
  const reads = new Map<string, CredentialRequestRead>();
  readIds.forEach((id, index) => {
    const read = requestRead(readResults[index]!);
    if (read) reads.set(id, read);
  });
  // Adjusting state in render keeps the first paint of a request and of its last line in step.
  const items = syncSessionCredentials(shown, list.data, reads);
  if (items !== shown) setShown(items);

  const open = items.some(item => item.state.kind !== "left");
  const device = useApprovalDevice(computerId, active && open);
  const keys = credentialKeysFor(computerId);

  /** Moves an item only from the state that the caller knows, so a late answer changes nothing. */
  const move = (
    id: string,
    from: SessionCredentialState["kind"],
    to: (item: SessionCredentialItem) => SessionCredentialItem
  ) =>
    setShown(previous =>
      previous.map(item =>
        item.request.request_id === id && item.state.kind === from ? to(item) : item
      )
    );
  const setState = (
    id: string,
    from: SessionCredentialState["kind"],
    state: SessionCredentialState
  ) => move(id, from, item => ({ ...item, state }));

  const send = async (id: string, decide: () => Promise<CredentialRequest>) => {
    try {
      const closed = await decide();
      move(id, "sending", item => settledItem(item, closed));
    } catch (error) {
      const failure = sentFailure(error);
      // An older read of this request can say `pending` for a decision that was saved.
      queryClient.removeQueries({ queryKey: keys.request(id) });
      setState(id, "sending", stateAfter(failure));
      if (failure.kind === "device") await device.reread();
    }
    await queryClient.invalidateQueries({ queryKey: keys.requests() });
  };

  const approve = async (item: SessionCredentialItem, scopeChoice: ApprovalScope) => {
    const { context, key } = device;
    const id = item.request.request_id;
    if (!item.subject || !context || !key) return;
    setState(id, "ready", { kind: "checking" });
    try {
      const proof = await signStatement({
        key,
        context,
        target: { purpose: "request", subjectId: item.subject.value.request_id, ...scopeChoice },
        subject: item.subject.bytes,
      });
      setState(id, "checking", { kind: "sending", decision: "approve" });
      await send(id, () => approveCredentialRequest(computerId, id, proof));
    } catch (error) {
      const canceled = systemCheckFailure(error).kind === "canceled";
      setState(id, "checking", { kind: "ready", notice: canceled ? null : { kind: "unsent" } });
    }
  };

  const deny = (item: SessionCredentialItem) => {
    const id = item.request.request_id;
    setState(id, "ready", { kind: "sending", decision: "deny" });
    return send(id, () => denyCredentialRequest(computerId, id));
  };

  return {
    items: supported ? items.filter(item => item.state.kind !== "left") : [],
    device,
    offline: computerIsOffline(list.error),
    approve,
    deny,
    leave: (id: string) => setState(id, "settled", { kind: "left" }),
  };
}
