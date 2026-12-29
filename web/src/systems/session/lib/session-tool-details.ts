import {
  type ToolEntryRevision,
  resolveToolResult,
  flattenTranscriptEntries,
  toolCardDetails,
} from "@compozy/client-core";
import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_cards";
import { queryOptions, type QueryClient } from "@tanstack/react-query";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { runtimeIdentityOptions } from "@/systems/status";
import { fetchSessionTranscript } from "../adapters/session-api";
import { fetchSessionToolDetail } from "../adapters/session-transcript-api";
import type { UIMessage } from "../types";
import { sessionKeys } from "./query-keys";
import type { SessionTranscriptData } from "./session-transcript-query";
import { toolPartResult } from "./tool-part-error";
import { isRecord } from "./timeline-message-parts";

/** An old daemon, or one that has not announced the feature yet, keeps inline results. */
export function transcriptToolMode(
  client: QueryClient,
  computerId?: ComputerId
): { tool_details?: "reference" } {
  const identity = client.getQueryData(runtimeIdentityOptions(true, computerId).queryKey);
  return identity?.capabilities?.includes("tool_details.v1") ? { tool_details: "reference" } : {};
}

export async function readTranscriptTail(
  client: QueryClient,
  workspace: string,
  id: string,
  signal: AbortSignal,
  computerId?: ComputerId,
  page: { limit?: number; before_sequence?: number } = {}
) {
  const identity = runtimeIdentityOptions(true, computerId);
  const state = client.getQueryState(identity.queryKey);
  if (state?.fetchStatus === "fetching" && !state.data) {
    await client.ensureQueryData(identity).catch(() => undefined);
  }
  const request = { ...page, ...transcriptToolMode(client, computerId) };
  return isRemoteComputerId(computerId)
    ? fetchSessionTranscript(workspace, id, request, signal, computerId)
    : fetchSessionTranscript(workspace, id, request, signal);
}

export interface ToolDetailScope extends ToolEntryRevision {
  computerId: ComputerId;
  profile: string;
  profileSwitch: number;
  workspaceId: string;
  sessionId: string;
  callId: string;
}

function staleDetail() {
  return new Error(m.transcript_cards_couldnt_load_tool_details({}, { locale: getLocale() }));
}

export function isCurrentToolEntry(client: QueryClient, scope: ToolDetailScope) {
  const keys = sessionKeys.forComputer(scope.computerId);
  const data = client.getQueryData<SessionTranscriptData>(
    keys.transcript(scope.workspaceId, scope.sessionId)
  );
  const head = data?.pages[0];
  return (
    head?.epoch === scope.epoch &&
    head.generation === scope.generation &&
    flattenTranscriptEntries(data).some(
      entry => entry.message.id === scope.entryId && entry.sequence === scope.sequence
    )
  );
}

function toolDetailPrefix(computerId: ComputerId, workspaceId: string, sessionId: string) {
  return [
    ...sessionKeys.forComputer(computerId).detail(workspaceId, sessionId),
    "tool-detail",
  ] as const;
}

const detailOwners = new WeakMap<QueryClient, Map<string, number>>();

/** A virtualized row can unmount for any duration. The last session window releases the results. */
export function retainSessionToolDetails(
  client: QueryClient,
  computerId: ComputerId,
  workspaceId: string,
  sessionId: string
) {
  const prefix = toolDetailPrefix(computerId, workspaceId, sessionId);
  const key = JSON.stringify(prefix);
  const owners = detailOwners.get(client) ?? new Map<string, number>();
  detailOwners.set(client, owners);
  owners.set(key, (owners.get(key) ?? 0) + 1);
  return () => {
    const count = owners.get(key) ?? 0;
    if (count > 1) {
      owners.set(key, count - 1);
      return;
    }
    owners.delete(key);
    client.removeQueries({ queryKey: prefix });
  };
}

export function sessionToolDetailOptions(scope: ToolDetailScope) {
  const {
    computerId,
    workspaceId,
    sessionId,
    profile,
    epoch,
    generation,
    entryId,
    callId,
    sequence,
  } = scope;
  const queryKey = [
    ...toolDetailPrefix(computerId, workspaceId, sessionId),
    profile,
    scope.profileSwitch,
    epoch,
    generation,
    entryId,
    callId,
    sequence,
  ] as const;
  return queryOptions({
    queryKey,
    queryFn: async ({ client, signal }) => {
      const detail = await fetchSessionToolDetail(
        workspaceId,
        sessionId,
        entryId,
        callId,
        profile,
        signal,
        computerId
      );
      const part: unknown = detail.part;
      if (
        signal.aborted ||
        detail.entry_id !== entryId ||
        detail.epoch !== epoch ||
        detail.generation !== generation ||
        detail.updated_sequence !== sequence ||
        !isRecord(part) ||
        part.toolCallId !== callId ||
        part.details != null ||
        !isCurrentToolEntry(client, scope)
      )
        throw staleDetail();
      return part;
    },
    retry: false,
    retryOnMount: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    staleTime: "static",
    gcTime: Number.POSITIVE_INFINITY,
  });
}

/** Use the same output and error conversion as a tool that arrived inline. */
export function completeToolMessage(
  message: UIMessage,
  part: Record<string, unknown>,
  locale: Locale
): UIMessage {
  const isError = part.state === "output-error" || part.isError === true;
  return {
    ...message,
    details: undefined,
    toolRevision: undefined,
    toolInput: isRecord(part.input) ? part.input : {},
    toolFieldOutput: part.output,
    toolResult: resolveToolResult(toolPartResult(part, isError, locale)),
    toolError: isError,
    toolTitle: typeof part.title === "string" ? part.title : message.toolTitle,
  };
}

/** A failed read lands on the card's Retry action. The match counter stays usable. */
export async function loadMatchedTool(
  client: QueryClient,
  scope: Omit<ToolDetailScope, keyof ToolEntryRevision>,
  cursor: number,
  partIndex: number
): Promise<void> {
  const key = sessionKeys
    .forComputer(scope.computerId)
    .transcript(scope.workspaceId, scope.sessionId);
  const data = client.getQueryData<SessionTranscriptData>(key);
  const head = data?.pages[0];
  const entry = flattenTranscriptEntries(data).find(
    candidate => candidate.start_sequence === cursor
  );
  const part: unknown = entry?.message.parts?.[partIndex];
  if (!head || !entry || !isRecord(part) || !toolCardDetails(part.details)) return;
  await client.prefetchQuery(
    sessionToolDetailOptions({
      ...scope,
      epoch: head.epoch,
      generation: head.generation,
      entryId: entry.message.id,
      sequence: entry.sequence,
    })
  );
}
