import {
  computerQueryKey,
  isRemoteComputerId,
  LOCAL_COMPUTER_ID,
  type ComputerId,
} from "@/lib/computer-scope";
import type {
  FetchSessionEventsParams,
  SessionListFilters,
  SessionSearchPreviewRequest,
  SessionSearchRequest,
  SessionTranscriptSearchMode,
} from "../types";
import { normalizeSessionListFilters } from "./session-list-query";

/**
 * The last part of the key of a query that reads every page of a catalog. The denial stores read
 * this query as one head page.
 */
export const SESSION_CATALOG_ALL_PAGES = "all-pages";

function normalizedEventParams(params: FetchSessionEventsParams = {}): FetchSessionEventsParams {
  const normalized: FetchSessionEventsParams = {};
  const since = params.since?.trim();
  const type = params.type?.trim();
  const agentName = params.agent_name?.trim();
  const turnID = params.turn_id?.trim();
  if (since) normalized.since = since;
  if (params.limit !== undefined) normalized.limit = params.limit;
  if (params.after_sequence !== undefined) normalized.after_sequence = params.after_sequence;
  if (type) normalized.type = type;
  if (agentName) normalized.agent_name = agentName;
  if (turnID) normalized.turn_id = turnID;
  return normalized;
}

export function sessionKeysFor(computerId: ComputerId = LOCAL_COMPUTER_ID) {
  const all = computerQueryKey(computerId, "sessions");
  const commandsRoot = computerQueryKey(computerId, "session-commands");
  const lists = () => [...all, "list"] as const;
  const workspaceLists = (workspace: string) => [...lists(), workspace.trim()] as const;
  const workspaceCommands = (workspace: string) => [...commandsRoot, workspace.trim()] as const;
  const historyCleanup = () => [...all, "history-cleanup"] as const;
  const workspaceLayouts = () => [...all, "workspace-layout"] as const;
  const labelCatalogs = () => [...all, "label-catalog"] as const;
  const searches = () => [...all, "search"] as const;
  const searchPreviews = () => [...all, "search-preview"] as const;
  const labelCatalogForProfile = (profile: string) => [...labelCatalogs(), profile.trim()] as const;
  const workspace = (ws: string) => [...all, "workspace", ws] as const;
  const byIdAll = () => [...all, "by-id"] as const;
  const byIdRoot = (id: string) => [...byIdAll(), id.trim()] as const;
  const detail = (ws: string, id: string) => [...workspace(ws), "detail", id] as const;
  const events = (ws: string, id: string) => [...detail(ws, id), "events"] as const;
  const transcriptSearchRoot = (ws: string, id: string) =>
    [...detail(ws, id), "transcript-search"] as const;
  const fileSearchRoot = (ws: string, id: string) => [...detail(ws, id), "files"] as const;
  const approvalIdentity = (profile: string, approvalId: string) =>
    ["component-approval", profile.trim(), approvalId] as const;
  const subagents = (ws: string, id: string) => [...detail(ws, id), "subagents"] as const;
  const sides = (ws: string, id: string) => [...detail(ws, id), "sides"] as const;
  const processes = (ws: string, id: string) => [...detail(ws, id), "processes"] as const;
  const linkCandidatesRoot = (ws: string, id: string) =>
    [...detail(ws, id), "link-candidates"] as const;

  return {
    all,
    deletions: () => [...all, "delete"] as const,
    archives: () => [...all, "archive"] as const,
    commandsRoot,
    workspaceCommands,
    commands: (ws: string, id: string) => [...workspaceCommands(ws), id.trim()] as const,
    lists,
    /** The recent messages that the sessions of this computer received. */
    messages: () => [...all, "messages"] as const,
    /** Exact cross-workspace attention counts — operator scope, no workspace segment. */
    attentionSummary: () => [...all, "attention-summary"] as const,
    /**
     * The catalog stream's connection status for one stream scope, written by the stream
     * and read by the polls it covers. The stream URL carries the profile scope.
     */
    catalogStreamStatus: (streamUrl: string) =>
      [...all, "catalog-stream-status", streamUrl] as const,
    /** Processes left running by stopped, archived, or unknown sessions — operator scope. */
    processesLeftRunning: () => [...all, "processes-left-running"] as const,
    /** Whether composer dictation is configured on this computer's daemon. */
    voiceStatus: () => [...all, "voice-status"] as const,
    /** The on-device dictation model, always on the daemon serving this page. */
    voiceLocalModel: () => [...all, "voice-local-model"] as const,
    /** Whether this browser can run the on-device dictation model. */
    voiceLocalSupport: () => [...all, "voice-local-support"] as const,
    /** Archived-history cleanup (#1717): one profile's run, and the dry runs the dialog previews. */
    historyCleanup,
    historyCleanupRun: (profile: string) => [...historyCleanup(), "run", profile.trim()] as const,
    historyCleanupPreview: (profile: string, request: unknown) =>
      [...historyCleanup(), "preview", profile.trim(), request] as const,
    workspaceLists,
    catalogPage: (filters: SessionListFilters) =>
      [...workspaceLists(filters.workspace_id ?? ""), "page", filters] as const,
    /** Every search of this computer. An entry holds message text, so a removal clears them all. */
    searches,
    /** One search across this computer's sessions; each text and scope is its own entry. */
    search: (request: SessionSearchRequest) => [...searches(), request] as const,
    searchPreviews,
    /** The part of one conversation that a search result previews. */
    searchPreview: (request: SessionSearchPreviewRequest) =>
      [...searchPreviews(), request] as const,
    launchPreview: (filters: SessionListFilters) => [...all, "launch-preview", filters] as const,
    /** One profile's session folders in a workspace; under the list family so catalog wakes reread it. */
    folders: (ws: string, profile: string) =>
      [...workspaceLists(ws), "folders", profile.trim()] as const,
    /** Every profile's project folders (issue #1044); a layout change rereads them all. */
    workspaceLayouts,
    /** One profile's project folders and project order in All projects. */
    workspaceLayout: (profile: string) => [...workspaceLayouts(), profile.trim()] as const,
    /** All label catalog queries for this computer (`_spec.md` §Web state and live updates). */
    labelCatalogs,
    labelCatalogForProfile,
    labelCatalog: (profile: string, archived: boolean) =>
      [...labelCatalogForProfile(profile), archived ? "archived" : "active"] as const,
    /** Root label assignments and revisions for one session. */
    rootLabelsRoot: (ws: string, id: string) => [...detail(ws, id), "labels"] as const,
    rootLabels: (ws: string, id: string, profile = "") =>
      [...detail(ws, id), "labels", profile.trim()] as const,
    workspaceActivity: (ws: string) => [...workspaceLists(ws), "activity"] as const,
    list: (filters: SessionListFilters = {}) => {
      const normalized = normalizeSessionListFilters(filters);
      return [...workspaceLists(normalized.workspace_id ?? ""), normalized] as const;
    },
    workspace,
    byIdAll,
    byIdRoot,
    byId: (id: string, profileKey: string) => [...byIdRoot(id), profileKey.trim()] as const,
    descendants: (id: string, profile: string) =>
      [...byIdRoot(id), "descendants", profile.trim()] as const,
    detail,
    events,
    eventsList: (ws: string, id: string, params: FetchSessionEventsParams = {}) =>
      [...events(ws, id), normalizedEventParams(params)] as const,
    history: (ws: string, id: string) => [...detail(ws, id), "history"] as const,
    clearConversation: (ws: string) => [...workspace(ws), "clear-conversation"] as const,
    rewindConversation: (ws: string) => [...workspace(ws), "rewind-conversation"] as const,
    checkpointsRoot: (ws: string, id: string) => [...detail(ws, id), "checkpoints"] as const,
    checkpoints: (ws: string, id: string, query = "", limit = 50) =>
      [...detail(ws, id), "checkpoints", { limit, q: query.trim() }] as const,
    rewindPreviewRoot: (ws: string, id: string) => [...detail(ws, id), "rewind-preview"] as const,
    rewindPreview: (ws: string, id: string, messageId: string) =>
      [...detail(ws, id), "rewind-preview", messageId.trim()] as const,
    transcript: (ws: string, id: string) => [...detail(ws, id), "transcript"] as const,
    /** A derived child's source transcript through the derive cut (#1885). */
    inheritedTranscript: (ws: string, id: string) =>
      [...detail(ws, id), "inherited-transcript"] as const,
    /** Operator-message outline over full retained history (S9). */
    transcriptOutline: (ws: string, id: string) =>
      [...detail(ws, id), "transcript-outline"] as const,
    /** Every committed full-history search of one session (S8). */
    transcriptSearchRoot,
    transcriptSearch: (
      ws: string,
      id: string,
      query: string,
      limit: number,
      match: SessionTranscriptSearchMode = "literal"
    ) =>
      [
        ...transcriptSearchRoot(ws, id),
        match === "literal" ? { limit, q: query } : { limit, match, q: query },
      ] as const,
    /** Mention-picker file search over the session's working directory; one entry per query. */
    fileSearchRoot,
    fileSearch: (ws: string, id: string, query: string, limit: number) =>
      [...fileSearchRoot(ws, id), { limit, q: query }] as const,
    goal: (ws: string, id: string) => [...detail(ws, id), "goal"] as const,
    clarifications: (ws: string, id: string) => [...detail(ws, id), "clarifications"] as const,
    /** Restart-durable interaction records read by one explicit daemon status. */
    interactions: (ws: string, id: string, status: string) =>
      [...detail(ws, id), "interactions", status] as const,
    inputQueue: (ws: string, id: string) => [...detail(ws, id), "input-queue"] as const,
    recap: (ws: string, id: string, limit?: number) =>
      [...detail(ws, id), "recap", limit ?? "default"] as const,
    usage: (ws: string, id: string) => [...detail(ws, id), "usage"] as const,
    usageTurns: (ws: string, id: string) => [...detail(ws, id), "usage-turns"] as const,
    /** What a continue/fork would carry; `""` is the whole-session cut. */
    derivePreview: (ws: string, id: string, messageId = "", profile?: string) =>
      [
        ...detail(ws, id),
        "derive-preview",
        messageId.trim(),
        ...(profile ? [profile] : []),
      ] as const,
    /** Client-held roster the session stream writes (`subagents_snapshot` / `subagent_updated`). */
    subagentRoster: (ws: string, id: string) => [...detail(ws, id), "subagent-roster"] as const,
    /** The bounded mid-prompt read that feeds the roster while the session SSE is closed. */
    subagentRosterPoll: (ws: string, id: string) =>
      [...detail(ws, id), "subagent-roster-poll"] as const,
    /** A parent's direct subagents, every page of the list route (S10, chip preview). */
    subagents,
    /** Short pages of the same list for a session row's subagent branch; parent invalidation reaches it. */
    subagentBranch: (ws: string, id: string) => [...subagents(ws, id), "branch"] as const,
    /** A session's side chats; `session_side_changed` for this parent rereads every variant. */
    sides,
    sidesList: (ws: string, id: string, archived: boolean) =>
      [...sides(ws, id), archived ? "archived" : "open"] as const,
    /** The session's daemon-owned monitors (composer monitor popover). */
    monitors: (ws: string, id: string) => [...detail(ws, id), "monitors"] as const,
    /** What MCP servers this session can use (composer MCP popover). */
    mcp: (ws: string, id: string) => [...detail(ws, id), "mcp"] as const,
    /** Processes the session started that are still running (composer processes popover). */
    processes,
    processesForProfile: (ws: string, id: string, profile: string) =>
      [...processes(ws, id), profile] as const,
    /** Everything linked to the session: under `detail`, so a detail sweep reaches it. */
    linkedWork: (ws: string, id: string) => [...detail(ws, id), "linked-work"] as const,
    /** Server pages of what this session could link, one entry per search. */
    linkCandidatesRoot,
    linkCandidates: (ws: string, id: string, kind: string, query: string) =>
      [...linkCandidatesRoot(ws, id), { kind, q: query }] as const,
    /** The agent-callable component library one profile sees for this session. */
    componentLibrary: (ws: string, id: string, profile: string) =>
      [...detail(ws, id), "component-library", profile.trim()] as const,
    /** The snapshot action ids one profile can run now on a persisted component block. */
    componentActions: (ws: string, id: string, profile: string, blockId: string) =>
      [...detail(ws, id), "component-actions", profile.trim(), blockId] as const,
    uncertainOperations: (profile: string, instanceId: string) =>
      [...all, "uncertain-operations", profile, instanceId] as const,
    heldActions: (ws: string, id: string, profile: string) =>
      [...detail(ws, id), "held-actions", profile.trim()] as const,
    matchesHeldActions: (key: readonly unknown[], profile: string, sessionId: string) =>
      key.at(-4) === "detail" &&
      key.at(-3) === sessionId &&
      key.at(-2) === "held-actions" &&
      key.at(-1) === profile.trim(),
    approvalDecision: (profile: string, approvalId: string) =>
      [...all, ...approvalIdentity(profile, approvalId), "decide"] as const,
    /** A tool approval one component action opened. */
    componentApproval: (ws: string, id: string, profile: string, approvalId: string) =>
      [...detail(ws, id), ...approvalIdentity(profile, approvalId)] as const,
    matchesApproval: (key: readonly unknown[], profile: string, id: string) => {
      const suffix = approvalIdentity(profile, id);
      return suffix.every((value, index) => key[key.length - suffix.length + index] === value);
    },
    contextReset: (ws: string, id: string) => [...detail(ws, id), "context-reset"] as const,
    toolArtifact: (ws: string, artifactURI: string) =>
      [...workspace(ws), "tool-artifact", artifactURI] as const,
  };
}

const localSessionKeys = sessionKeysFor();

export const sessionKeys = {
  ...localSessionKeys,
  forComputer: (computerId?: ComputerId) =>
    isRemoteComputerId(computerId) ? sessionKeysFor(computerId) : localSessionKeys,
};
