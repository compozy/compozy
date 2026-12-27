import type { components } from "@compozy/client";

import { ComputerApiError } from "./api-error";
import {
  jsonPost,
  jsonRequest,
  sessionPath,
  withQuery,
  type ComputerCalls,
} from "./computer-calls";
import type {
  RemoveSessionOptions,
  RuntimeOptions,
  SessionActionsApi,
  SessionChangeFile,
  SessionChanges,
  SessionLabel,
  SessionLabelCatalog,
  SessionLabels,
} from "./session-actions";
import type { SessionPayload, SessionRef, SessionSummary } from "./sessions";

type Schemas = components["schemas"];
type PatchTarget = Pick<SessionChangeFile, "path" | "old_path">;

/** The limits of the computer for one patch request. */
const PATCH_MAX_PATHS = 20;
const PATCH_MAX_PATH_BYTES = 8192;

const queuePath = (ref: SessionRef, queueEntryId: string) =>
  `${sessionPath(ref)}/prompt/queue/${encodeURIComponent(queueEntryId)}`;

const treeQuery = ({ withChildren, processes }: RemoveSessionOptions) => ({
  ...(withChildren ? { with_children: "true" } : {}),
  ...(processes ? { processes } : {}),
});

/** Splits the files into requests that the computer accepts, in order. */
function patchBatches(files: readonly PatchTarget[]): PatchTarget[][] {
  const batches: PatchTarget[][] = [];
  let bytes = 0;
  for (const file of files) {
    // One UTF-16 unit takes three bytes of UTF-8 at most.
    const size = (file.path.length + (file.old_path?.length ?? 0)) * 3;
    const batch = batches.at(-1);
    if (!batch || batch.length === PATCH_MAX_PATHS || bytes + size > PATCH_MAX_PATH_BYTES) {
      batches.push([file]);
      bytes = size;
    } else {
      batch.push(file);
      bytes += size;
    }
  }
  return batches;
}

function patchQuery(revision: string, files: readonly PatchTarget[]) {
  return {
    revision,
    path: files.map(file => file.path),
    // The computer pairs both lists by position.
    ...(files.some(file => file.old_path)
      ? { old_path: files.map(file => file.old_path ?? "") }
      : {}),
  };
}

function toRuntimeOptions(response: Schemas["MobileRuntimeOptionsResponse"]): RuntimeOptions {
  return {
    providers: response.providers.map(provider => ({
      id: provider.id,
      name: provider.display_name,
      models: provider.models.map(model => ({
        id: model.id,
        name: model.display_name,
        efforts: model.reasoning_efforts,
        defaultEffort: model.default_reasoning_effort ?? null,
        speeds: model.speeds,
      })),
    })),
  };
}

/** What the actions share with the session reads. */
export interface SessionSummaries {
  summarize(computerId: string, session: SessionPayload): Promise<SessionSummary>;
  /** Only a list read carries labels. Null forgets them until the next list read. */
  rememberLabels(ref: SessionRef, labels: SessionLabel[] | null): void;
}

/** Implements the session actions with the routes that a phone can use (`_dx.md`, D9). */
export function createComputerSessionActions(
  { call, read }: ComputerCalls,
  { summarize, rememberLabels }: SessionSummaries
): SessionActionsApi {
  const catalogs = new Map<string, SessionLabelCatalog>();

  async function readCatalog(computerId: string): Promise<SessionLabelCatalog> {
    const catalog = await read<SessionLabelCatalog>(computerId, "/api/session-labels");
    catalogs.set(computerId, catalog);
    return catalog;
  }

  /** The answer has only IDs, and the summaries need the names and colors of the catalog. */
  async function settleLabels(ref: SessionRef, answer: SessionLabels): Promise<SessionLabels> {
    const known = catalogs.get(ref.computerId);
    try {
      const current = known?.revision === answer.catalog_revision;
      const { labels } = current ? known : await readCatalog(ref.computerId);
      const ids = new Set(answer.label_ids);
      rememberLabels(
        ref,
        labels.filter(label => ids.has(label.id))
      );
    } catch {
      // The change itself succeeded. No labels are better than the labels before it.
      rememberLabels(ref, null);
    }
    return answer;
  }

  async function act(ref: SessionRef, path: string, init: RequestInit): Promise<SessionSummary> {
    const { session } = await read<Schemas["SessionResponse"]>(ref.computerId, path, init);
    return summarize(ref.computerId, session);
  }

  return {
    rename: (ref, name) => act(ref, sessionPath(ref), jsonRequest("PATCH", { name })),

    setPinned: (ref, pinned) =>
      act(ref, `${sessionPath(ref)}/pin`, { method: pinned ? "POST" : "DELETE" }),

    archive: (ref, { stop, ...options } = {}) =>
      act(
        ref,
        withQuery(`${sessionPath(ref)}/archive`, {
          ...(stop ? { stop: "true" } : {}),
          ...treeQuery(options),
        }),
        { method: "POST" }
      ),

    unarchive: ref => act(ref, `${sessionPath(ref)}/unarchive`, { method: "POST" }),

    async remove(ref, options = {}) {
      await call(ref.computerId, withQuery(sessionPath(ref), treeQuery(options)), {
        method: "DELETE",
      });
    },

    async descendants(ref) {
      const { sessions } = await read<Schemas["SessionsResponse"]>(
        ref.computerId,
        `${sessionPath(ref)}/descendants`
      );
      return Promise.all(sessions.map(session => summarize(ref.computerId, session)));
    },

    moveToLater: (ref, { reason, returnAt } = {}) =>
      act(
        ref,
        `${sessionPath(ref)}/later`,
        jsonPost({ ...(reason ? { reason } : {}), ...(returnAt ? { return_at: returnAt } : {}) })
      ),

    resumeFromLater: (ref, { withChildren } = {}) =>
      act(
        ref,
        `${sessionPath(ref)}/resume-later`,
        jsonPost(withChildren ? { with_children: true } : {})
      ),

    unbindWorktree: (ref, expectedWorktreeId) =>
      act(
        ref,
        withQuery(`${sessionPath(ref)}/worktree`, { expected_worktree_id: expectedWorktreeId }),
        {
          method: "DELETE",
        }
      ),

    async fork(ref, { messageId, name, idempotencyKey }) {
      const { derived } = await read<Schemas["SessionDeriveResponse"]>(
        ref.computerId,
        `${sessionPath(ref)}/fork`,
        jsonPost({
          idempotency_key: idempotencyKey,
          ...(messageId ? { message_id: messageId } : {}),
          ...(name ? { name } : {}),
        })
      );
      // A repeated request answers with the first fork, which the user can have deleted since.
      if (derived.child_deleted) {
        throw new ComputerApiError({ status: 404, code: "session_not_found" });
      }
      return { ...ref, sessionId: derived.child_session_id };
    },

    labelCatalog: readCatalog,

    async labels(ref) {
      const path = `${sessionPath(ref)}/labels`;
      return settleLabels(ref, await read<SessionLabels>(ref.computerId, path));
    },

    async changeLabels(ref, change) {
      const path = `${sessionPath(ref)}/labels`;
      const init = jsonRequest("PATCH", change);
      return settleLabels(ref, await read<SessionLabels>(ref.computerId, path, init));
    },

    async replaceQueued(ref, queueEntryId, text, { messageId, idempotencyKey }) {
      const { input } = await read<Schemas["SessionInputResponse"]>(
        ref.computerId,
        queuePath(ref, queueEntryId),
        jsonRequest("PUT", { text, message_id: messageId, idempotency_key: idempotencyKey })
      );
      return input;
    },

    async steerQueued(
      ref,
      queueEntryId,
      text,
      { messageId, idempotencyKey },
      { expectedTurnId } = {}
    ) {
      const { prompt } = await read<Schemas["SendPromptResultResponse"]>(
        ref.computerId,
        `${queuePath(ref, queueEntryId)}/steer`,
        jsonPost({
          text,
          message_id: messageId,
          idempotency_key: idempotencyKey,
          ...(expectedTurnId ? { expected_turn_id: expectedTurnId } : {}),
        })
      );
      return prompt;
    },

    async removeQueued(ref, queueEntryId) {
      await call(ref.computerId, queuePath(ref, queueEntryId), { method: "DELETE" });
    },

    async runtimeOptions(computerId) {
      return toRuntimeOptions(
        await read<Schemas["MobileRuntimeOptionsResponse"]>(
          computerId,
          "/api/mobile/runtime-options"
        )
      );
    },

    setRuntime: (ref, { provider, model, reasoning_effort, speed }, expectedRevision) =>
      act(
        ref,
        `${sessionPath(ref)}/runtime`,
        // `runtime` can come from a payload with `acp_options`, which the computer refuses.
        jsonRequest("PUT", {
          expected_revision: expectedRevision,
          runtime: { provider, model, reasoning_effort, speed },
        })
      ),

    clearRuntime: (ref, expectedRevision) =>
      act(
        ref,
        withQuery(`${sessionPath(ref)}/runtime`, { expected_revision: String(expectedRevision) }),
        { method: "DELETE" }
      ),

    changes: ref => read<SessionChanges>(ref.computerId, `${sessionPath(ref)}/changes`),

    async changePatches(ref, revision, files) {
      const responses = await Promise.all(
        patchBatches(files).map(batch =>
          read<Schemas["SessionChangePatchesResponse"]>(
            ref.computerId,
            withQuery(`${sessionPath(ref)}/changes/patches`, patchQuery(revision, batch))
          )
        )
      );
      return responses.flatMap(response => response.patches);
    },

    async usage(ref) {
      const { usage } = await read<Schemas["SessionUsageResponse"]>(
        ref.computerId,
        `${sessionPath(ref)}/usage`
      );
      return usage;
    },
  };
}
