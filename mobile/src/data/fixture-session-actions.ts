import type { PromptSend, SendPromptResult } from "@compozy/client-core";

import { ComputerApiError } from "./api-error";
import {
  fixtureChangePatches,
  fixtureLabelCatalog,
  fixtureRuntimeOptions,
  fixtureSessionChanges,
  fixtureSessionUsage,
} from "./fixture-session-details";
import type { FixtureEntry } from "./fixture-transcripts";
import type { SessionActionsApi, SessionLabelChange, SessionLabels } from "./session-actions";
import type {
  QueuedInput,
  SessionRef,
  SessionSummary,
  StreamHandlers,
  TranscriptFrame,
} from "./sessions";

/** A message that waits in the queue. An edit gives it a new identity and keeps its entry ID. */
export interface QueuedSend {
  entryId: string;
  send: PromptSend;
}

export interface LiveSession {
  summary: SessionSummary;
  entries: FixtureEntry[];
  sequence: number;
  queue: QueuedSend[];
  streams: Set<StreamHandlers<TranscriptFrame>>;
  turn: ReturnType<typeof setInterval> | null;
}

/** The state that the actions share with the other calls of the fixture computer. */
export interface FixtureSessionState {
  sessions: Map<string, LiveSession>;
  /** Waits like a network call. Throws when the computer is offline. */
  reach(computerId: string): Promise<void>;
  open(ref: SessionRef): Promise<LiveSession>;
  add(summary: SessionSummary, entries: FixtureEntry[]): LiveSession;
  /** Changes a row without a new activity time, and reports the change to the lists. */
  update(session: LiveSession, summary: Partial<SessionSummary>): void;
  /** Reports to the lists that a session came or went. */
  notify(): void;
  /** Ends a turn without the start of the next queued message. */
  halt(session: LiveSession): void;
  startTurn(session: LiveSession, send: PromptSend): void;
  queuedInput(session: LiveSession, queued: QueuedSend): QueuedInput;
}

const refused = (status: number, code: string | null) => new ComputerApiError({ status, code });

/** The labels after a change. A label of a "single" group replaces the one that the group has. */
function applyLabels(ids: readonly string[], change: SessionLabelChange): string[] {
  const { labels, groups } = fixtureLabelCatalog;
  const groupOf = (id: string) => labels.find(label => label.id === id)?.group_id ?? null;
  const single = new Set(groups.filter(group => group.mode === "single").map(group => group.id));
  const add = change.add ?? [];
  const cleared = new Set<string | null>(
    add.map(groupOf).filter(group => group !== null && single.has(group))
  );
  if (change.clear_group) cleared.add(change.clear_group);
  const changed = new Set([...add, ...(change.remove ?? [])]);
  const kept = ids.filter(id => !changed.has(id) && !cleared.has(groupOf(id)));
  return [...kept, ...add];
}

/** The session actions in memory. Each one changes the state that the lists and screens read. */
export function createFixtureSessionActions(state: FixtureSessionState): SessionActionsApi {
  const { sessions, reach, open, update } = state;
  const labelRevisions = new Map<string, number>();
  const forks = new Map<string, string>();
  const steered = new Map<string, SendPromptResult>();

  function children(sessionId: string): LiveSession[] {
    return [...sessions.values()]
      .filter(({ summary }) => summary.tree_parent_session_id === sessionId)
      .flatMap(child => [child, ...children(child.summary.id)]);
  }

  /** The session of an action, and the sessions under it when the action includes them. */
  const family = (session: LiveSession, withChildren = false) =>
    withChildren ? [session, ...children(session.summary.id)] : [session];

  function labelsOf({ summary }: LiveSession): SessionLabels {
    return {
      root_id: summary.id,
      revision: `root-${labelRevisions.get(summary.id) ?? 0}`,
      catalog_revision: fixtureLabelCatalog.revision,
      label_ids: (summary.session_labels ?? []).map(label => label.id),
    };
  }

  function queued(session: LiveSession, entryId: string): QueuedSend {
    const found = session.queue.find(item => item.entryId === entryId);
    if (!found) throw refused(404, "queue_entry_not_found");
    return found;
  }

  function selectRuntime(
    session: LiveSession,
    selected: SessionSummary["runtime"]["selected"],
    expectedRevision: number
  ): SessionSummary {
    const { runtime } = session.summary;
    if (runtime.selection_revision !== expectedRevision) throw refused(409, null);
    update(session, {
      runtime: { ...runtime, selected, selection_revision: expectedRevision + 1 },
    });
    return session.summary;
  }

  return {
    async rename(ref, name) {
      const session = await open(ref);
      update(session, { name });
      return session.summary;
    },
    async setPinned(ref, pinned) {
      const session = await open(ref);
      update(session, { pinned_at: pinned ? new Date().toISOString() : null });
      return session.summary;
    },
    async archive(ref, { stop = false, withChildren } = {}) {
      const session = await open(ref);
      const targets = family(session, withChildren);
      if (!stop && targets.some(({ summary }) => summary.turn_running)) {
        throw refused(409, "session_archive_requires_stopped");
      }
      for (const target of targets) {
        state.halt(target);
        update(target, {
          archived_at: new Date().toISOString(),
          pinned_at: null,
          badge: "stopped",
          board_column: "done",
          state: "stopped",
          turn_running: false,
          pending_interactions: [],
        });
      }
      return session.summary;
    },
    async unarchive(ref) {
      const session = await open(ref);
      update(session, { archived_at: null });
      return session.summary;
    },
    async remove(ref, { withChildren } = {}) {
      const session = await open(ref);
      for (const target of family(session, withChildren)) {
        state.halt(target);
        sessions.delete(target.summary.id);
        for (const stream of target.streams) stream.onClose();
      }
      state.notify();
    },
    async descendants(ref) {
      const session = await open(ref);
      return children(session.summary.id).map(child => child.summary);
    },

    async moveToLater(ref, { reason, returnAt } = {}) {
      const session = await open(ref);
      update(session, {
        later: {
          parked_at: new Date().toISOString(),
          pending_messages: session.queue.length,
          reason,
          return_at: returnAt ?? null,
        },
      });
      return session.summary;
    },
    async resumeFromLater(ref, { withChildren } = {}) {
      const session = await open(ref);
      for (const target of family(session, withChildren)) {
        if (target.summary.later) {
          update(target, { later: null, returned_from_later_at: new Date().toISOString() });
        }
      }
      return session.summary;
    },

    async unbindWorktree(ref, expectedWorktreeId) {
      const session = await open(ref);
      if (session.summary.worktree_id !== expectedWorktreeId)
        throw refused(409, "session_worktree_conflict");
      if (session.summary.turn_running) throw refused(409, "session_busy");
      update(session, {
        worktree_id: undefined,
        worktree_missing: undefined,
        worktree_name: undefined,
      });
      return session.summary;
    },

    async fork(ref, { messageId, name, idempotencyKey }) {
      const source = await open(ref);
      const earlier = forks.get(idempotencyKey);
      if (earlier && !sessions.has(earlier)) throw refused(404, "session_not_found");
      if (earlier) return { ...ref, sessionId: earlier };
      const last = messageId
        ? source.entries.findIndex(entry => entry.message.id === messageId)
        : source.entries.length - 1;
      if (messageId && last < 0) throw refused(404, "message_not_found");
      const now = new Date().toISOString();
      const id = `ses_fork_${forks.size + 1}`;
      state.add(
        {
          ...source.summary,
          id,
          name: name ?? `Fork: ${source.summary.name ?? source.summary.agent_name}`,
          badge: "idle",
          board_column: "done",
          state: "active",
          turn_running: false,
          pending_interactions: [],
          pinned_at: null,
          archived_at: null,
          later: null,
          created_at: now,
          updated_at: now,
        },
        source.entries.slice(0, last + 1)
      );
      forks.set(idempotencyKey, id);
      state.notify();
      return { ...ref, sessionId: id };
    },

    async labelCatalog(computerId) {
      await reach(computerId);
      return fixtureLabelCatalog;
    },
    async labels(ref) {
      return labelsOf(await open(ref));
    },
    async changeLabels(ref, change) {
      const session = await open(ref);
      const current = labelsOf(session);
      if (
        change.expected_revision !== current.revision ||
        change.catalog_revision !== current.catalog_revision
      ) {
        throw refused(409, "session_label_stale");
      }
      const ids = new Set(applyLabels(current.label_ids, change));
      labelRevisions.set(session.summary.id, (labelRevisions.get(session.summary.id) ?? 0) + 1);
      update(session, {
        session_labels: fixtureLabelCatalog.labels.filter(label => ids.has(label.id)),
      });
      return labelsOf(session);
    },

    async replaceQueued(ref, queueEntryId, text, identity) {
      const session = await open(ref);
      const entry = queued(session, queueEntryId);
      entry.send = { ...entry.send, ...identity, text };
      update(session, {});
      return state.queuedInput(session, entry);
    },
    async steerQueued(ref, queueEntryId, text, identity) {
      const session = await open(ref);
      const earlier = steered.get(identity.idempotencyKey);
      if (earlier) return { ...earlier, replayed: true };
      const entry = queued(session, queueEntryId);
      session.queue = session.queue.filter(item => item !== entry);
      state.halt(session);
      state.startTurn(session, { ...entry.send, ...identity, text });
      const result: SendPromptResult = {
        delivery: "direct",
        disposition: "steering",
        steer_delivery: "injected",
        idempotency_key: identity.idempotencyKey,
        message_id: identity.messageId,
        queue_position: 0,
        replayed: false,
        status: "steering",
      };
      steered.set(identity.idempotencyKey, result);
      return result;
    },
    async removeQueued(ref, queueEntryId) {
      const session = await open(ref);
      const entry = queued(session, queueEntryId);
      session.queue = session.queue.filter(item => item !== entry);
      update(session, {});
    },

    async runtimeOptions(computerId) {
      await reach(computerId);
      return fixtureRuntimeOptions;
    },
    async setRuntime(ref, selection, expectedRevision) {
      return selectRuntime(await open(ref), selection, expectedRevision);
    },
    async clearRuntime(ref, expectedRevision) {
      return selectRuntime(await open(ref), null, expectedRevision);
    },

    async changes(ref) {
      await open(ref);
      return fixtureSessionChanges;
    },
    async changePatches(ref, revision, files) {
      await open(ref);
      if (revision !== fixtureSessionChanges.revision) throw refused(409, "changes_stale");
      const paths = new Set(files.map(file => file.path));
      return fixtureChangePatches.filter(patch => paths.has(patch.path));
    },
    async usage(ref) {
      await open(ref);
      return fixtureSessionUsage;
    },
  };
}
