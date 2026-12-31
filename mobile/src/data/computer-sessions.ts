import type { components } from "@compozy/client";
import {
  PROMPT_SEND_HEADERS,
  numberFromEventID,
  parseStreamPayload,
  promptSendBody,
  sessionStreamQuery,
  type PromptAttachmentRef,
} from "@compozy/client-core";
import { parseAgentAppearance } from "@compozy/client-core/identity";

import { toComputerApiError } from "./api-error";
import { createComputerSessionActions } from "./computer-session-actions";
import { createComputerCalls, jsonPost, sessionPath, withQuery } from "./computer-calls";
import { toSessionSummary } from "./session-summary";
import { sharedListStream } from "./shared-list-stream";
import type {
  CachedSessionList,
  FacetQuery,
  SessionListChange,
  SessionListOrder,
  SessionListQuery,
  SessionOptions,
  SessionPayload,
  SessionsApi,
  StreamHandle,
  StreamHandlers,
  TranscriptFrame,
  TranscriptPageData,
} from "./sessions";

type Schemas = components["schemas"];
type SessionLabel = Schemas["SessionLabel"];

interface StreamEvent {
  id: string;
  event: string;
  data: string;
}

/**
 * The calls that reach a computer. They match the exports of `compozy-bridge`, so the app passes
 * `bridgeFetch`, `bridgeDataUriFetch`, `openBridgeStream`, and `encodeMultipart` without an adapter.
 * Tests pass fakes.
 */
export interface ComputerTransport {
  reportFailure?(computerId: string, code: string): void;
  canWatchAllProfiles?(computerId: string): boolean;
  fetchFor(computerId: string): typeof fetch;
  /** As `fetchFor`, but the text of a good answer is its body as a `data:` URI. */
  dataUriFetchFor(computerId: string): typeof fetch;
  /** Opens an event stream. The transport reconnects and resumes by itself after a drop. */
  openStream(
    computerId: string,
    path: string,
    lastEventId: string | null,
    onEvent: (event: StreamEvent) => void,
    handlers: { onError?(error: Error): void; onClose?(): void }
  ): StreamHandle;
  encodeMultipart(
    parts: { name: string; value: Uint8Array; filename?: string; contentType?: string }[]
  ): { body: Uint8Array; contentType: string };
  /** Reads a local file of the phone. */
  readFile(uri: string): Promise<Uint8Array>;
}

/** The encrypted storage of the list cache. */
export interface SessionCacheStore {
  read(): Promise<CachedSessionList[]>;
  write(lists: CachedSessionList[]): Promise<void>;
}

const LIST_PAGE_LIMIT = 50;
/** Small, because the output of one tool call can hold megabytes of images. */
const TRANSCRIPT_PAGE_LIMIT = 20;
const TRANSCRIPT_SNAPSHOT_EVENT = "transcript_snapshot";
const TRANSCRIPT_DELTA_EVENT = "transcript_delta";
/** Catalog events that change a list row. Notices of other features do not. */
const LIST_EVENTS = new Set(["session_catalog_changed", "session_attention_changed"]);
/** The kind of a change that only concerns the named session. An attention event has no kind. */
const SESSION_CHANGE_KIND = "upserted";

/** A request of a subagent, or of a session that is set aside for later, also needs an answer. */
const WAITING_FILTER = {
  badge: "waiting-for-auth,waiting-for-input",
  subagents: "include",
  later: "include",
};

/** What the desktop list shows: child sessions with their parents, and no automation runs. */
const CATALOG_FILTER = {
  subagents: "exclude",
  exclude_automation: "true",
  include_ancestors: "true",
};

/** The badges of the sessions that need the user or work now. */
const ACTIVE_BADGES = "needs-attention,waiting-for-auth,waiting-for-input,failed,running";

type QueryParams = Record<string, string | readonly string[]>;

/** The computer does not let a phone send one of the fields. */
const REFUSED_FIELD_CODE = "field_not_allowed_for_device_kind";

/** After this time the phone reads the project names again, because a user can rename a project. */
const PROJECT_NAMES_MAX_AGE_MS = 60_000;

interface ProjectNames {
  names: ReadonlyMap<string, string>;
  askedAt: number;
}

/** What the phone remembers about the computers of one account. */
const createMemory = () => ({
  projects: new Map<string, ProjectNames>(),
  /** Only a list read carries labels, so one session takes them from the last list or label change. */
  labels: new Map<string, SessionLabel[]>(),
});

export interface ComputerSessionsApi extends SessionsApi {
  /** Sign-out: nothing about the computers of this account stays in memory. */
  reset(): void;
}

const labelKey = (computerId: string, sessionId: string) => `${computerId}:${sessionId}`;

function facetParams(name: string, matchName: string, facet: FacetQuery | undefined): QueryParams {
  if (!facet?.values.length) return {};
  return {
    [name]: facet.values,
    ...(facet.match === "is_not" ? { [matchName]: "is_not" } : {}),
  };
}

function queryParams(query: SessionListQuery): QueryParams {
  const { text, labelIds, excludedLabelIds, withoutLabelGroupIds } = query;
  return {
    ...(text ? { q: text } : {}),
    ...facetParams("workspace_ids", "workspace_match", query.projects),
    ...facetParams("kind", "kind_match", query.kinds),
    ...facetParams("agents", "agents_match", query.agents),
    ...facetParams("model", "model_match", query.models),
    ...(labelIds?.length ? { label: labelIds } : {}),
    ...(excludedLabelIds?.length ? { exclude_label: excludedLabelIds } : {}),
    ...(withoutLabelGroupIds?.length ? { without_label_group: withoutLabelGroupIds } : {}),
    ...(query.unlabeled ? { unlabeled: "true" } : {}),
    // Words find a subagent by its name, and the type decides about subagents by itself.
    ...(text || query.kinds?.values.length ? { subagents: "include" } : {}),
    ...(query.automation ? { exclude_automation: "false" } : {}),
    // A match keeps its parents, whatever their own state.
    ancestor_scope: "thread",
  };
}

function orderParams(order: SessionListOrder | undefined): QueryParams {
  if (!order) return { sort: "attention" };
  return "sort" in order
    ? { sort: order.sort }
    : { sort: "label", label_sort_group: order.labelGroupId };
}

interface CatalogChange {
  kind?: string;
  session_id?: string;
  source_session_id?: string;
  /** A computer with an earlier release does not send it. */
  activity_only?: boolean;
}

function listChange({ event, data }: StreamEvent): { value: SessionListChange } | null {
  if (!LIST_EVENTS.has(event)) return null;
  const change = parseStreamPayload<CatalogChange>(data);
  // A change of the label catalog or of the folders names no session.
  const sessionIds = [change?.session_id, change?.source_session_id].flatMap(id =>
    id ? [id] : []
  );
  const kind = change?.kind ?? SESSION_CHANGE_KIND;
  return {
    value: {
      sessionIds,
      ...(kind !== SESSION_CHANGE_KIND ? { wholeList: true } : {}),
      ...(change?.activity_only ? { activityOnly: true } : {}),
    },
  };
}

function transcriptFrame(event: StreamEvent): TranscriptFrame | null {
  const cursor = numberFromEventID(event.id) ?? 0;
  if (event.event === TRANSCRIPT_SNAPSHOT_EVENT) {
    const snapshot = parseStreamPayload<Schemas["TranscriptSnapshotPayload"]>(event.data);
    return snapshot && { kind: "snapshot", cursor, snapshot };
  }
  if (event.event === TRANSCRIPT_DELTA_EVENT) {
    const delta = parseStreamPayload<Schemas["TranscriptDeltaPayload"]>(event.data);
    return delta && { kind: "delta", cursor, delta };
  }
  return null;
}

/** Implements the session calls over a transport, with the routes that a phone can use. */
export function createComputerSessionsApi(
  transport: ComputerTransport,
  cache: SessionCacheStore
): ComputerSessionsApi {
  // Each sign-out replaces it, so a late answer writes into the memory of the old account.
  let memory = createMemory();

  const { call, read } = createComputerCalls(transport.fetchFor, transport.reportFailure);
  const images = createComputerCalls(transport.dataUriFetchFor, transport.reportFailure);

  async function readProjectNames(
    computerId: string,
    sessions: readonly SessionPayload[]
  ): Promise<ReadonlyMap<string, string>> {
    const { projects } = memory;
    try {
      const { workspaces } = await read<Schemas["WorkspacesResponse"]>(
        computerId,
        "/api/workspaces"
      );
      const names = new Map(workspaces.map(workspace => [workspace.id, workspace.name]));
      // A session of a removed project keeps its ID. The empty name stops a read on every refresh.
      const asked = [
        ...(projects.get(computerId)?.names.keys() ?? []),
        ...sessions.map(({ workspace_id }) => workspace_id),
      ];
      for (const id of asked) if (id && !names.has(id)) names.set(id, "");
      projects.set(computerId, { names, askedAt: Date.now() });
      return names;
    } catch {
      // The rows show the folder name until the next read.
      return projects.get(computerId)?.names ?? new Map();
    }
  }

  async function namesFor(
    computerId: string,
    sessions: readonly SessionPayload[]
  ): Promise<ReadonlyMap<string, string>> {
    const known = memory.projects.get(computerId);
    const complete = sessions.every(
      ({ workspace_id }) => !workspace_id || known?.names.has(workspace_id)
    );
    if (!known || !complete) return readProjectNames(computerId, sessions);
    if (Date.now() - known.askedAt >= PROJECT_NAMES_MAX_AGE_MS) {
      known.askedAt = Date.now();
      // The rows do not wait for a slow answer. The next read of the list shows a new name.
      void readProjectNames(computerId, sessions);
    }
    return known.names;
  }

  async function summarize(computerId: string, session: SessionPayload) {
    const summary = toSessionSummary(session, await namesFor(computerId, [session]));
    const session_labels =
      session.session_labels ?? memory.labels.get(labelKey(computerId, session.id));
    return session_labels ? { ...summary, session_labels } : summary;
  }

  function openStream<Event>(
    computerId: string,
    path: string,
    handlers: StreamHandlers<Event>,
    decode: (event: StreamEvent) => { value: Event } | null
  ): StreamHandle {
    return transport.openStream(
      computerId,
      path,
      null,
      event => {
        const decoded = decode(event);
        if (decoded) handlers.onEvent(decoded.value);
      },
      {
        onError: cause => {
          const error = toComputerApiError(cause);
          if (error.code) transport.reportFailure?.(computerId, error.code);
          handlers.onError(error);
        },
        onClose: () => handlers.onClose(),
      }
    );
  }

  return {
    ...createComputerSessionActions(
      { call, read },
      {
        summarize,
        rememberLabels(ref, next) {
          const key = labelKey(ref.computerId, ref.sessionId);
          if (next) memory.labels.set(key, next);
          else memory.labels.delete(key);
        },
      }
    ),

    reset() {
      memory = createMemory();
    },

    async list(computerId, options = {}) {
      const { labels } = memory;
      const { cursor, limit = LIST_PAGE_LIMIT, waiting, pinned, active, order, query } = options;
      const response = await read<Schemas["SessionCatalogResponse"]>(
        computerId,
        withQuery("/api/sessions", {
          all_workspaces: "true",
          all_profiles: "true",
          ...orderParams(order),
          skip_total: "true",
          include_labels: "true",
          ...(waiting ? WAITING_FILTER : CATALOG_FILTER),
          ...(pinned ? { pinned: "only" } : {}),
          ...(active ? { badge: ACTIVE_BADGES } : {}),
          ...(query ? queryParams(query) : {}),
          limit: String(limit),
          ...(cursor ? { cursor } : {}),
        })
      );
      const { sessions, ancestors = [], page } = response;
      const names = await namesFor(computerId, [...sessions, ...ancestors]);
      const summaries = (rows: readonly SessionPayload[]) =>
        rows.map(row => {
          labels.set(labelKey(computerId, row.id), row.session_labels ?? []);
          return toSessionSummary(row, names);
        });
      return {
        sessions: summaries(sessions),
        ancestors: summaries(ancestors),
        nextCursor: page.has_more ? (page.next_cursor ?? null) : null,
        // A removed project has an empty name.
        projects: [...names].flatMap(([id, name]) => (name ? [{ id, name }] : [])),
      };
    },

    watchList: sharedListStream((computerId, handlers) =>
      openStream(
        computerId,
        withQuery("/api/sessions/catalog-stream", {
          all_workspaces: "true",
          ...(transport.canWatchAllProfiles?.(computerId) ? { all_profiles: "true" } : {}),
        }),
        handlers,
        listChange
      )
    ),

    readCache: () => cache.read(),
    writeCache: lists => cache.write(lists),

    async get(ref) {
      const { session } = await read<Schemas["SessionResponse"]>(
        ref.computerId,
        withQuery(sessionPath(ref), { all_profiles: "true" })
      );
      return summarize(ref.computerId, session);
    },

    async markSeen(ref, options) {
      await call(
        ref.computerId,
        `${sessionPath(ref)}/mark-seen`,
        options?.acknowledgeBlockers ? jsonPost({ acknowledge_blockers: true }) : { method: "POST" }
      );
    },
    markFamilySeen(ref) {
      return read<Schemas["SessionMarkSeenBatchResponse"]>(
        ref.computerId,
        "/api/sessions/mark-seen",
        jsonPost({ root_session_id: ref.sessionId, acknowledge_blockers: true })
      );
    },
    subagents(ref, cursor) {
      return read<Schemas["SubagentListPayload"]>(
        ref.computerId,
        withQuery(`${sessionPath(ref)}/subagents`, { limit: "200", ...(cursor ? { cursor } : {}) })
      );
    },

    async stop(ref) {
      const { state } = await read<Schemas["SessionStopPayload"]>(
        ref.computerId,
        `${sessionPath(ref)}/stop`,
        jsonPost({ wait: false })
      );
      return state;
    },

    transcript(ref, { beforeSequence, limit = TRANSCRIPT_PAGE_LIMIT } = {}) {
      return read<TranscriptPageData>(
        ref.computerId,
        withQuery(`${sessionPath(ref)}/transcript`, {
          limit: String(limit),
          ...(beforeSequence === undefined ? {} : { before_sequence: String(beforeSequence) }),
        })
      );
    },

    openTranscript(ref, cursor, handlers) {
      return openStream(
        ref.computerId,
        withQuery(`${sessionPath(ref)}/stream`, sessionStreamQuery(cursor)),
        handlers,
        event => {
          const frame = transcriptFrame(event);
          return frame && { value: frame };
        }
      );
    },

    async sendPrompt(ref, send) {
      const { prompt } = await read<Schemas["SendPromptResultResponse"]>(
        ref.computerId,
        `${sessionPath(ref)}/prompt`,
        jsonPost(promptSendBody(send), PROMPT_SEND_HEADERS)
      );
      return prompt;
    },

    async queuedPrompts(ref) {
      const { inputs } = await read<Schemas["SessionInputListResponse"]>(
        ref.computerId,
        `${sessionPath(ref)}/prompt/queue`
      );
      return inputs.filter(input => input.status === "queued");
    },

    async cancelTurn(ref) {
      await call(ref.computerId, `${sessionPath(ref)}/prompt/cancel`, { method: "POST" });
    },

    async uploadImage(ref, image) {
      const { body, contentType } = transport.encodeMultipart([
        {
          name: "file",
          value: await transport.readFile(image.uri),
          filename: image.name,
          contentType: image.mimeType,
        },
      ]);
      const { attachment } = await read<Schemas["SessionAttachmentUploadResponse"]>(
        ref.computerId,
        `${sessionPath(ref)}/attachments`,
        { method: "POST", headers: { "Content-Type": contentType }, body: body as BodyInit }
      );
      return attachmentRef(attachment);
    },

    async attachmentImage(ref, attachmentId) {
      const response = await images.call(
        ref.computerId,
        `${sessionPath(ref)}/attachments/${encodeURIComponent(attachmentId)}/bytes`
      );
      // The image stays in memory. Only the session list goes to the phone's storage (Rule 35).
      return { uri: await response.text() };
    },

    async options(computerId, workspaceId): Promise<SessionOptions> {
      const response = await read<Schemas["MobileSessionOptionsResponse"]>(
        computerId,
        withQuery("/api/mobile/session-options", workspaceId ? { workspace_id: workspaceId } : {})
      );
      return {
        projects: response.workspaces.map(({ id, name }) => ({ id, name })),
        agents: response.agents.map(agent => ({
          name: agent.name,
          displayName: agent.display_name,
          appearance: parseAgentAppearance(agent.appearance),
          provider: agent.provider ?? null,
          model: agent.model ?? null,
          reasoningEffort: agent.reasoning_effort ?? null,
          isDefault: agent.default,
        })),
      };
    },

    async create(computerId, { workspaceId, agentName, idempotencyKey }) {
      const body = { workspace: workspaceId, agent_name: agentName };
      const post = (fields: Record<string, string>) =>
        read<Schemas["SessionResponse"]>(computerId, "/api/sessions", jsonPost(fields));
      const { session } = await post({ ...body, idempotency_key: idempotencyKey }).catch(
        (cause: unknown) => {
          // A computer with an older version refuses the key, and it created nothing.
          const { code, field } = toComputerApiError(cause);
          if (code !== REFUSED_FIELD_CODE || (field && field !== "idempotency_key")) throw cause;
          return post(body);
        }
      );
      // Navigation needs only the new session reference. Do not wait for the project list.
      return toSessionSummary(session, memory.projects.get(computerId)?.names ?? new Map());
    },
  };
}

/** The upload answer also has `created_at`, which the prompt body does not accept. */
function attachmentRef(attachment: Schemas["SessionAttachmentPayload"]): PromptAttachmentRef {
  const { id, name, kind, mime_type, bytes, sha256, width, height } = attachment;
  return { id, name, kind, mime_type, bytes, sha256, width, height };
}
