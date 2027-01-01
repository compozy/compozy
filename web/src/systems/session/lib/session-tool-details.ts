import {
  flattenTranscriptEntries,
  resolveToolResult,
  type ToolEntryRevision,
} from "@compozy/client-core";
import { isRecord } from "@compozy/client-core/transcript";
import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_cards";
import { queryOptions, type Query, type QueryClient } from "@tanstack/react-query";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { runtimeIdentityOptions } from "@/systems/status";
import { fetchSessionTranscript } from "../adapters/session-api";
import { fetchSessionToolDetail } from "../adapters/session-transcript-api";
import type { UIMessage } from "../types";
import { sessionKeys } from "./query-keys";
import { sessionQueryEntry } from "./session-query-policy";
import { toolPartSequence, type SessionTranscriptData } from "./session-transcript-query";
import { toolPartResult } from "./tool-part-error";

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

type ToolPage = SessionTranscriptData["pages"][number];
type ToolEntry = ToolPage["entries"][number];

// Only the live page changes on most batches. Index a page once for all retained results.
const pageEntries = new WeakMap<ToolPage["entries"], Map<string, ToolEntry>>();
function entryOnPage(page: ToolPage, entryId: string) {
  let byId = pageEntries.get(page.entries);
  if (!byId) {
    byId = new Map();
    for (const entry of page.entries) byId.set(entry.message.id, entry);
    pageEntries.set(page.entries, byId);
  }
  return byId.get(entryId);
}

// A turn can contain many open tools. Scan its parts once per entry revision.
const partRevisions = new WeakMap<ToolEntry, Map<string, number>>();
function revisionForCall(entry: ToolEntry, callId: string) {
  let revisions = partRevisions.get(entry);
  if (!revisions) {
    revisions = new Map();
    for (const part of entry.message.parts) {
      if (!("toolCallId" in part)) continue;
      const sequence = toolPartSequence(part, entry.sequence);
      if (sequence !== undefined) revisions.set(part.toolCallId, sequence);
    }
    partRevisions.set(entry, revisions);
  }
  return revisions.get(callId);
}

function hasToolRevision(data: SessionTranscriptData | undefined, scope: ToolDetailScope) {
  const head = data?.pages[0];
  if (!data || head?.epoch !== scope.epoch || head.generation !== scope.generation) return false;
  for (const page of data.pages) {
    const entry = entryOnPage(page, scope.entryId);
    if (entry) return revisionForCall(entry, scope.callId) === scope.sequence;
  }
  return false;
}

export function isCurrentToolEntry(client: QueryClient, scope: ToolDetailScope) {
  const key = sessionKeys
    .forComputer(scope.computerId)
    .transcript(scope.workspaceId, scope.sessionId);
  return hasToolRevision(client.getQueryData<SessionTranscriptData>(key), scope);
}

function toolDetailPrefix(computerId: ComputerId, workspaceId: string, sessionId: string) {
  return [
    ...sessionKeys.forComputer(computerId).detail(workspaceId, sessionId),
    "tool-detail",
  ] as const;
}

interface DetailOwner {
  windows: number;
  results: Map<Query, ToolDetailScope>;
  unsubscribe: () => void;
}

const detailOwners = new WeakMap<QueryClient, Map<string, DetailOwner>>();

// Track only successful reads, including virtualized rows. A replaced or removed part
// must release its payload even if the reader never scrolls to that row again.
function observeToolRevisions(
  client: QueryClient,
  computerId: ComputerId,
  workspaceId: string,
  sessionId: string
): DetailOwner {
  const key = sessionKeys.forComputer(computerId).transcript(workspaceId, sessionId);
  const hash = client.defaultQueryOptions({ queryKey: key }).queryHash;
  const results = new Map<Query, ToolDetailScope>();
  const cache = client.getQueryCache();
  const unsubscribe = cache.subscribe(event => {
    if (event.type === "removed") results.delete(event.query);
    if (results.size === 0 || event.query.queryHash !== hash) return;
    if (event.type !== "removed" && !(event.type === "updated" && event.action.type === "success"))
      return;
    const data = client.getQueryData<SessionTranscriptData>(key);
    for (const [query, scope] of results) {
      if (!hasToolRevision(data, scope)) cache.remove(query);
    }
  });
  return { windows: 0, results, unsubscribe };
}

/** A virtualized row can unmount for any duration. The last session window releases the results. */
export function retainSessionToolDetails(
  client: QueryClient,
  computerId: ComputerId,
  workspaceId: string,
  sessionId: string
) {
  const prefix = toolDetailPrefix(computerId, workspaceId, sessionId);
  const key = JSON.stringify(prefix);
  const owners = detailOwners.get(client) ?? new Map<string, DetailOwner>();
  detailOwners.set(client, owners);
  const owner = owners.get(key) ?? observeToolRevisions(client, computerId, workspaceId, sessionId);
  owner.windows += 1;
  owners.set(key, owner);
  return () => {
    owner.windows -= 1;
    if (owner.windows > 0) return;
    owner.unsubscribe();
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
  const prefix = toolDetailPrefix(computerId, workspaceId, sessionId);
  const queryKey = [
    ...prefix,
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
        (detail.part_updated_sequence ?? detail.updated_sequence) !== sequence ||
        !isRecord(part) ||
        part.toolCallId !== callId ||
        part.details != null ||
        !isCurrentToolEntry(client, scope)
      )
        throw staleDetail();
      const owner = detailOwners.get(client)?.get(JSON.stringify(prefix));
      const query = sessionQueryEntry(client, queryKey);
      if (owner && query) owner.results.set(query, scope);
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
  if (!head || !entry || !isRecord(part) || part.toolCallId !== scope.callId) return;
  const sequence = toolPartSequence(part, entry.sequence);
  if (sequence === undefined) return;
  await client.prefetchQuery(
    sessionToolDetailOptions({
      ...scope,
      epoch: head.epoch,
      generation: head.generation,
      entryId: entry.message.id,
      sequence,
    })
  );
}
