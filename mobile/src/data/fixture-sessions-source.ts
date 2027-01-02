import type { PromptAttachmentRef, PromptSend, SendPromptResult } from "@compozy/client-core";

import { ComputerApiError } from "./api-error";
import { fixtureAlwaysOnSessions } from "./fixture-always-on";
import { fixtureDayCards, fixtureDayReportsTranscript } from "./fixture-day-cards";
import { fixtureImageUri } from "./fixture-image";
import {
  createFixtureSessionActions,
  type LiveSession,
  type QueuedSend,
} from "./fixture-session-actions";
import {
  fixtureCommands,
  fixtureHomeSessions,
  fixtureSessionOptionsFor,
  fixtureSessionSummary,
  fixtureStudioSessions,
} from "./fixture-sessions";
import {
  agentMessage,
  fixtureAttachment,
  fixtureTranscriptsBySession,
  textPart,
  userMessage,
  type FixtureEntry,
} from "./fixture-transcripts";
import { FIXTURE_NOW, fixtureComputersByStatus } from "./fixtures";
import type {
  CachedSessionList,
  QueuedInput,
  SessionListChange,
  SessionRef,
  SessionsApi,
  SessionSummary,
  StreamHandlers,
  TranscriptMessage,
} from "./sessions";

const ONLINE_COMPUTER = "cmp_studio";
const FENCE = { epoch: 1, generation: 1 } as const;
const TOKEN_MS = 120;

const REPLY =
  "I read the project and started with the smallest change. The importer now keeps the event, and " +
  "its test covers the case from your prompt. Next I run the full test suite and report the result.";

/** The always-on agent of the ledger has two day cards. */
const TRANSCRIPTS: Readonly<Record<string, FixtureEntry[]>> = {
  ...fixtureTranscriptsBySession,
  ses_ledger_guard: fixtureDayReportsTranscript,
};

const delay = (ms: number) => new Promise<void>(resolve => setTimeout(resolve, ms));

/** How long the turn of a fixture session runs when the app opens. */
const TURN_AGE_MS = 134_000;

/** A turn in progress, as the computer reports it. */
function runningTurn(turnId: string, startedAt: number): SessionSummary["activity"] {
  return {
    turn_id: turnId,
    turn_started_at: new Date(startedAt).toISOString(),
    iteration_current: 0,
    iteration_max: 0,
    idle_seconds: 0,
    elapsed_seconds: 0,
    elapsed_ms: 0,
  };
}

/**
 * Moves the fixture times to today, so the app shows the same ages as the gallery. Every session
 * ran, so its agent reported its commands.
 */
function toToday(session: SessionSummary, startedAt: number): SessionSummary {
  const today = (time: string) => startedAt - (FIXTURE_NOW.getTime() - Date.parse(time));
  const updatedAt = today(session.updated_at);
  // An agent without a check has an empty time.
  const check = (time: string | null) => time && new Date(today(time)).toISOString();
  const { instance_summary: instance } = session;
  return {
    ...session,
    created_at: new Date(today(session.created_at)).toISOString(),
    updated_at: new Date(updatedAt).toISOString(),
    available_commands: fixtureCommands,
    instance_summary: instance && {
      ...instance,
      last_check_at: check(instance.last_check_at),
      next_wake_at: check(instance.next_wake_at),
    },
    activity: session.turn_running
      ? runningTurn(`turn_${session.id}`, updatedAt - TURN_AGE_MS)
      : undefined,
  };
}

/**
 * Sessions in memory, with one computer online. A prompt starts a simulated turn that streams its
 * answer, so the whole flow runs in Expo Go: send, queue, stop, images, and a new session.
 */
export function createFixtureSessionsApi(latencyMs: number): SessionsApi {
  const startedAt = Date.now();
  const sessions = new Map<string, LiveSession>();
  const watchers = new Set<StreamHandlers<SessionListChange>>();
  const results = new Map<string, SendPromptResult>();
  const images = new Map<string, string>([[fixtureAttachment.id, fixtureImageUri]]);
  let created = 0;
  let cache: CachedSessionList[] = [
    {
      computer: fixtureComputersByStatus.offline.computer,
      sessions: fixtureHomeSessions.map(session => toToday(session, startedAt)),
      savedAt: new Date(startedAt).toISOString(),
    },
  ];

  function add(summary: SessionSummary, entries: FixtureEntry[]): LiveSession {
    const session: LiveSession = {
      summary,
      entries,
      sequence: entries.at(-1)?.sequence ?? 0,
      queue: [],
      streams: new Set(),
      turn: null,
    };
    sessions.set(summary.id, session);
    return session;
  }

  for (const session of [...fixtureStudioSessions, ...fixtureAlwaysOnSessions]) {
    add(toToday(session, startedAt), [...(TRANSCRIPTS[session.id] ?? [])]);
  }

  async function reach(computerId: string): Promise<void> {
    await delay(latencyMs);
    if (computerId !== ONLINE_COMPUTER) throw new ComputerApiError({ status: 0, code: "offline" });
  }

  async function open(ref: SessionRef): Promise<LiveSession> {
    await reach(ref.computerId);
    const session = sessions.get(ref.sessionId);
    if (!session) throw new ComputerApiError({ status: 404, code: "session_not_found" });
    return session;
  }

  function notify() {
    for (const watcher of watchers) watcher.onEvent({ sessionIds: [] });
  }

  function update(session: LiveSession, summary: Partial<SessionSummary>) {
    session.summary = { ...session.summary, ...summary };
    notify();
  }

  /** A change that counts as activity, so the row moves in the list. */
  function change(session: LiveSession, summary: Partial<SessionSummary>) {
    update(session, { ...summary, updated_at: new Date().toISOString() });
  }

  function halt(session: LiveSession) {
    if (session.turn) clearInterval(session.turn);
    session.turn = null;
  }

  /** Adds a message, or replaces it when it is the last one, and streams the change. */
  function write(session: LiveSession, message: TranscriptMessage) {
    session.sequence += 1;
    const last = session.entries.at(-1);
    const update = last?.message.id === message.id;
    const entry: FixtureEntry = {
      message,
      sequence: session.sequence,
      start_sequence: update ? last.start_sequence : session.sequence,
    };
    session.entries = [...(update ? session.entries.slice(0, -1) : session.entries), entry];
    for (const stream of session.streams) {
      stream.onEvent({
        kind: "delta",
        cursor: session.sequence,
        delta: {
          ...FENCE,
          cursor: session.sequence,
          entries: [entry],
          has_more: false,
          max_sequence: session.sequence,
          session_id: session.summary.id,
        },
      });
    }
  }

  function endTurn(session: LiveSession) {
    halt(session);
    const next = session.queue.shift();
    if (next) startTurn(session, next.send);
    else {
      change(session, {
        badge: "idle",
        board_column: "done",
        turn_running: false,
        activity: undefined,
      });
    }
  }

  function startTurn(session: LiveSession, send: PromptSend) {
    write(session, userMessage(send.messageId, send.text, send.attachments));
    // The turn runs what the user selected, as on the computer.
    const { runtime, provider } = session.summary;
    change(session, {
      badge: "running",
      board_column: "working",
      turn_running: true,
      activity: runningTurn(`turn_${send.messageId}`, Date.now()),
      available_commands: fixtureCommands,
      runtime: {
        ...runtime,
        status: "ready",
        effective: runtime.selected ?? runtime.effective ?? runtime.last_known,
      },
      provider: runtime.selected?.provider ?? provider,
    });
    const words = REPLY.split(" ");
    let count = 0;
    session.turn = setInterval(() => {
      count += 1;
      const text = words.slice(0, count).join(" ");
      write(session, agentMessage(`${send.messageId}_answer`, [textPart(text)]));
      if (count === words.length) endTurn(session);
    }, TOKEN_MS);
  }

  function queuedInput(session: LiveSession, { entryId, send }: QueuedSend): QueuedInput {
    return {
      id: entryId,
      session_id: session.summary.id,
      message_id: send.messageId,
      idempotency_key: send.idempotencyKey,
      text: send.text,
      attachments: [...send.attachments],
      status: "queued",
      mode: "queue",
      delivery: "after_turn",
      held: false,
      queue_generation: 1,
      enqueued_at: session.summary.updated_at,
    };
  }

  return {
    ...createFixtureSessionActions({
      sessions,
      reach,
      open,
      add,
      update,
      notify,
      halt,
      startTurn,
      queuedInput,
    }),

    async list(computerId, { waiting, pinned, alwaysOn, profile } = {}) {
      await reach(computerId);
      const rows = [...sessions.values()]
        .map(item => item.summary)
        .filter(row => !row.archived_at && !row.later)
        .filter(row => !waiting || row.pending_interactions.length > 0)
        .filter(row => !pinned || row.pinned_at)
        .filter(row => !alwaysOn || row.instance_summary)
        .filter(row => !profile || row.profile_name === profile);
      // One page holds every fixture session, so the list sorts and filters it on the phone.
      return { sessions: rows, nextCursor: null };
    },
    watchList(_computerId, handlers) {
      watchers.add(handlers);
      return { close: () => void watchers.delete(handlers) };
    },
    async readCache() {
      return cache;
    },
    async writeCache(lists) {
      cache = lists;
    },

    async get(ref) {
      return (await open(ref)).summary;
    },
    async subagents(ref) {
      await open(ref);
      return { subagents: [], next_cursor: null };
    },
    async dayCards(computerId, instanceId, limit) {
      await reach(computerId);
      return fixtureDayCards.filter(card => card.instance_id === instanceId).slice(0, limit);
    },
    async markFamilySeen(ref) {
      const root = await open(ref);
      const family = [root.summary, ...(await this.descendants(ref))];
      let marked = 0,
        acknowledged = 0;
      for (const row of family) {
        if (!row.attention_dismissible && !row.attention_acknowledgeable) continue;
        // react-doctor-disable-next-line react-doctor/async-await-in-loop -- Each write changes the shared fixture list. A fixed order keeps the stories stable.
        await this.markSeen({ ...ref, sessionId: row.id }, { acknowledgeBlockers: true });
        marked++;
        if (row.attention_acknowledgeable) acknowledged++;
      }
      return { marked, acknowledged, skipped: 0, failures: [] };
    },
    async markSeen(ref, options) {
      const session = await open(ref);
      const { badge } = session.summary;
      if (options?.acknowledgeBlockers && session.summary.attention_acknowledgeable) {
        change(session, {
          badge: "waiting",
          attention_acknowledged: true,
          attention_acknowledgeable: false,
          attention_dismissible: false,
          board_column: "waiting",
        });
      } else if (badge === "done" || badge === "failed" || session.summary.attention_dismissible) {
        change(session, { badge: "idle", board_column: "done", attention_dismissible: false });
      }
    },

    async stop(ref) {
      const session = await open(ref);
      halt(session);
      session.queue = [];
      change(session, {
        badge: "stopped",
        board_column: "done",
        state: "stopped",
        turn_running: false,
        pending_interactions: [],
      });
      return "stopped";
    },

    async transcript(ref, { beforeSequence = Infinity, limit = 80 } = {}) {
      const session = await open(ref);
      const before = session.entries.filter(entry => entry.start_sequence < beforeSequence);
      const entries = before.slice(-limit);
      return {
        ...FENCE,
        entries,
        limit,
        has_older: before.length > entries.length,
        max_sequence: session.sequence,
        next_before_sequence: entries[0]?.start_sequence,
      };
    },
    openTranscript(ref, cursor, handlers) {
      let closed = false;
      void open(ref).then(
        session => {
          if (closed) return;
          session.streams.add(handlers);
          const after = cursor.afterSequence ?? 0;
          handlers.onEvent({
            kind: "delta",
            cursor: session.sequence,
            delta: {
              ...FENCE,
              cursor: session.sequence,
              entries: session.entries.filter(entry => entry.sequence > after),
              has_more: false,
              max_sequence: session.sequence,
              session_id: session.summary.id,
            },
          });
        },
        (error: ComputerApiError) => {
          if (closed) return;
          handlers.onError(error);
          handlers.onClose();
        }
      );
      return {
        close() {
          closed = true;
          sessions.get(ref.sessionId)?.streams.delete(handlers);
        },
      };
    },

    async sendPrompt(ref, send) {
      const session = await open(ref);
      const earlier = results.get(send.idempotencyKey);
      if (earlier) return { ...earlier, replayed: true };
      const running = session.summary.turn_running;
      // Steer and interrupt both answer at once here. Only their results differ.
      const now = running && (send.mode === "steer" || send.mode === "interrupt");
      const queued = running && !now;
      if (queued) session.queue.push({ entryId: `input_${send.messageId}`, send });
      else {
        halt(session);
        startTurn(session, send);
      }
      const result: SendPromptResult = {
        delivery: queued ? "after_turn" : "direct",
        disposition: queued
          ? "queued"
          : now
            ? send.mode === "steer"
              ? "steering"
              : "interrupting"
            : "direct",
        idempotency_key: send.idempotencyKey,
        message_id: send.messageId,
        queue_position: queued ? session.queue.length : 0,
        replayed: false,
        status: "accepted",
      };
      results.set(send.idempotencyKey, result);
      return result;
    },
    async queuedPrompts(ref) {
      const session = await open(ref);
      return session.queue.map(item => queuedInput(session, item));
    },
    async cancelTurn(ref) {
      const session = await open(ref);
      session.summary = { ...session.summary, pending_interactions: [] };
      endTurn(session);
    },

    async uploadImage(ref, image): Promise<PromptAttachmentRef> {
      await open(ref);
      await delay(latencyMs);
      const id = `att_${images.size + 1}`;
      images.set(id, image.uri);
      return {
        id,
        name: image.name,
        kind: "image",
        mime_type: image.mimeType,
        bytes: image.bytes,
        sha256: "",
        width: image.width,
        height: image.height,
      };
    },
    async attachmentImage(ref, attachmentId) {
      await open(ref);
      return { uri: images.get(attachmentId) ?? fixtureImageUri };
    },

    async options(computerId, workspaceId) {
      await reach(computerId);
      return fixtureSessionOptionsFor(workspaceId);
    },
    async create(computerId, input) {
      await reach(computerId);
      created += 1;
      const { projects, agents } = fixtureSessionOptionsFor(input.workspaceId);
      const project = projects.find(item => item.id === input.workspaceId);
      const agent = agents.find(item => item.name === input.agentName);
      const session = add(
        fixtureSessionSummary({
          id: `ses_new_${created}`,
          agent_name: input.agentName,
          provider: agent?.provider ?? null,
          runtime: {
            status: "unbound",
            selection_revision: 0,
            last_known: agent?.provider
              ? {
                  provider: agent.provider,
                  model: agent.model ?? undefined,
                  reasoning_effort: agent.reasoningEffort ?? undefined,
                }
              : null,
          },
          workspace_id: input.workspaceId,
          workspace_name: project?.name ?? null,
          workspace_path: null,
          created_at: new Date().toISOString(),
          updated_at: new Date().toISOString(),
        }),
        []
      );
      change(session, {});
      return session.summary;
    },
  };
}
