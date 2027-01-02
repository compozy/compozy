import { getContext } from "@/integrations/tanstack-query/root-context";
import { pendingBrowserAnnotationsStore } from "@/systems/browser";
import {
  onlineManager,
  QueryClient,
  QueryClientProvider,
  QueryObserver,
  type InfiniteData,
} from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import {
  composerDraftAttachmentFiles,
  recordComposerDraftAttachments,
  retainComposerDraftUpload,
  retainedComposerDraftUpload,
} from "../../lib/session-composer-attachment-drafts";
import { sessionStore } from "../../stores/session-store";
import { sessionDeparturesStore, sessionIsLeaving } from "../../stores/session-departures-store";
import {
  useClearSessionConversation,
  useArchiveSession,
  useCreateSession,
  useDeleteSession,
  useSessionDeletedByOperator,
  useSessionDeletionPending,
  useSessionArchivePending,
  useRepairSession,
  useRenameSession,
  useStopSession,
  useUnarchiveSession,
} from "../use-session-actions";
import { useSendSessionPrompt } from "../use-session-prompt-actions";
import { useSessionRewind } from "../use-session-rewind";
import {
  useSessionInputs,
  useCancelSessionInput,
  useClearSessionInputs,
  usePromoteSessionInput,
  useReplaceSessionInput,
} from "../use-session-inputs";
import { sessionScopedDetailOptions } from "../../lib/query-options";
import {
  sessionCatalogPageQueryOptions,
  sessionFacetsOptions,
} from "../../lib/session-catalog-options";
import { sessionKeys } from "../../lib/query-keys";
import { reportBatch } from "../../lib/session-batch-feedback";
import { listSessionDescendants } from "../../adapters/session-archive-api";
import type { SessionTranscriptData } from "../../lib/session-transcript-query";
import type {
  SessionGoalCommandResult,
  SessionInputPayload,
  SessionInputsResponse,
  SessionMessage,
  SessionPayload,
  SessionsResponse,
} from "../../types";
import { PROFILE_AGGREGATE, resetProfileViews, setProfileView } from "@/systems/profiles";

vi.mock("../../adapters/session-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/session-api")>()),
  clearSessionConversation: vi.fn(),
  archiveSession: vi.fn(),
  archiveSessionTree: vi.fn(),
  deleteSessionTree: vi.fn(),
  cancelQueuedSessionPrompt: vi.fn(),
  clearSessionInputs: vi.fn(),
  createSession: vi.fn(),
  deleteSession: vi.fn(),
  fetchSession: vi.fn(),
  fetchSessionInputs: vi.fn(),
  repairSession: vi.fn(),
  renameSession: vi.fn(),
  setSessionParent: vi.fn(),
  setSessionRuntime: vi.fn(),
  clearSessionParent: vi.fn(),
  promoteSessionInputToSteer: vi.fn(),
  replaceSessionInput: vi.fn(),
  rewindSession: vi.fn(),
  stopSession: vi.fn(),
  sendSessionPrompt: vi.fn(),
  unarchiveSession: vi.fn(),
}));

vi.mock("../../adapters/session-archive-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/session-archive-api")>()),
  listSessionDescendants: vi.fn(),
}));

vi.mock("../../adapters/session-side-api", () => ({
  fetchSessionSides: vi.fn(async () => ({ sides: [] })),
}));
import { fetchSessionSides } from "../../adapters/session-side-api";
import { sideChatIdleFixture } from "../../mocks/side-chat-fixtures";

vi.mock("../../adapters/session-mark-seen-api", () => ({
  markSessionSeen: vi.fn(),
  markSessionsSeen: vi.fn(),
}));
import { markSessionSeen, markSessionsSeen } from "../../adapters/session-mark-seen-api";
import { useMarkSessionSeenAction } from "../use-mark-session-seen";
import { useSessionSubagentActions } from "../use-session-subagent-actions";

vi.mock("../../adapters/session-later-api", () => ({
  moveSessionToLater: vi.fn(),
  resumeSessionFromLater: vi.fn(),
}));
import { moveSessionToLater, resumeSessionFromLater } from "../../adapters/session-later-api";

vi.mock("../../adapters/subagent-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/subagent-api")>()),
  deleteSubagent: vi.fn(),
  deleteSubagentOfChildSession: vi.fn(),
}));
import { deleteSubagent, deleteSubagentOfChildSession } from "../../adapters/subagent-api";
import type { SubagentView } from "../../components/subagents/types";
import { subagentSelectionKey } from "../../lib/subagent-selection";

vi.mock("../../adapters/session-owner-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/session-owner-api")>()),
  fetchSessionById: vi.fn(),
}));
import { fetchSessionById } from "../../adapters/session-owner-api";

vi.mock("@/systems/workspace/hooks/use-active-workspace", () => ({
  useActiveWorkspace: () => ({
    activeWorkspaceId: "ws_alpha",
    runtimeWorkspaceId: "ws_alpha",
    breadthMode: "focused",
    registeredWorkspaces: [{ id: "ws_alpha", name: "alpha" }],
  }),
}));

vi.mock("@/lib/user-feedback", () => ({ notifyUser: vi.fn() }));

import {
  cancelQueuedSessionPrompt,
  archiveSession,
  archiveSessionTree,
  deleteSessionTree,
  clearSessionConversation,
  clearSessionInputs,
  createSession,
  deleteSession,
  fetchSession,
  fetchSessionInputs,
  repairSession,
  renameSession,
  setSessionParent,
  setSessionRuntime,
  clearSessionParent,
  promoteSessionInputToSteer,
  replaceSessionInput,
  rewindSession,
  sendSessionPrompt,
  stopSession,
  unarchiveSession,
} from "../../adapters/session-api";
import { SessionApiError, SessionGoalCommandError } from "../../adapters/session-api-errors";
import { toast } from "@compozy/ui";
import { notifyUser } from "@/lib/user-feedback";
import { withSessionProcessSummary } from "../../mocks/process-fixtures";
import { useSessionLifecycleActions } from "../use-session-lifecycle-actions";
import { useSessionReparent } from "../use-session-reparent";
import { refreshSubagentParents } from "../subagent-action-runner";
import { computerQueryKey } from "@/lib/computer-scope";
import { subagentDeleteWithheld } from "../use-session-delete-subagents";
import { sessionSameSetupRuntimeFailed, useSessionSameSetup } from "../use-session-same-setup";
import type { SessionLifecycleActionHandlers } from "../session-lifecycle-types";
import { sessionPermissionDefaults } from "@/systems/session/mocks/fixtures";

beforeEach(() => {
  vi.mocked(listSessionDescendants).mockResolvedValue([]);
  vi.spyOn(toast, "error").mockReturnValue("toast");
  vi.spyOn(toast, "success").mockReturnValue("toast");
  vi.spyOn(toast, "info").mockReturnValue("toast");
});
const WORKSPACE_ID = "ws_alpha";

const queuedInput: SessionInputPayload = {
  delivery: "after_turn",
  held: false,
  enqueued_at: "2026-08-03T18:00:00Z",
  id: "input-original",
  mode: "queue",
  queue_generation: 1,
  session_id: "sess-created",
  status: "queued",
  text: "Original queued input",
};

function createWrapper(queryClient: QueryClient) {
  return ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);
}

const createdSession: SessionPayload = {
  board_column: "done",
  pull_request: null,
  pull_request_lookup: null,
  supervision: null,
  profile_id: "00000000000000000000000000",
  profile_name: "default",
  scope: "workspace",
  ...sessionPermissionDefaults,
  effective_workspace_access: "",
  id: "sess-created",
  name: "Created session",
  agent_name: "claude-agent",
  runtime: {
    status: "ready",
    transition: "initial_bind",
    effective: { provider: "claude" },
    selection_revision: 0,
  },
  workspace_id: "ws_alpha",
  workspace_path: "/workspace/alpha",
  state: "active",
  badge: "idle",
  attachable: true,
  archived_at: null,
  available_commands: [],
  pending_interactions: [],
  created_at: "2026-04-20T10:00:00Z",
  updated_at: "2026-04-20T10:00:01Z",
};

const staleCreatedSession: SessionPayload = {
  ...createdSession,
  name: "Stale session",
  state: "starting",
};

const existingSession: SessionPayload = {
  ...createdSession,
  id: "sess-existing",
  name: "Existing session",
  updated_at: "2026-04-19T10:00:00Z",
};

const otherWorkspaceSession: SessionPayload = {
  ...createdSession,
  id: "sess-other",
  workspace_id: "ws_beta",
  workspace_path: "/workspace/beta",
  name: "Other workspace session",
};

function sessionListCache(sessions: SessionPayload[]): InfiniteData<SessionsResponse, unknown> {
  return {
    pages: [
      {
        sessions,
        page: { has_more: false, limit: 50, total: sessions.length },
      },
    ],
    pageParams: [undefined],
  };
}

function cachedRows(client: QueryClient, key: readonly unknown[]): SessionPayload[] {
  const data = client.getQueryData<InfiniteData<SessionsResponse, unknown>>(key);
  return data?.pages.flatMap(page => page.sessions) ?? [];
}

function cachedIds(client: QueryClient, key: readonly unknown[]): string[] {
  return cachedRows(client, key).map(({ id }) => id);
}

function transcriptCache(messageId = "history-1"): SessionTranscriptData {
  const message: SessionMessage = {
    id: messageId,
    role: "assistant",
    parts: [{ type: "text", text: "existing" }],
  };
  return {
    pages: [
      {
        cursor: 1,
        entries: [{ message, sequence: 1, start_sequence: 1 }],
        epoch: 1,
        generation: 1,
        has_older: false,
        limit: 200,
        max_sequence: 1,
      },
    ],
    pageParams: [undefined],
  };
}

describe("session actions", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    sessionStore.trigger.allDraftsDiscarded();
    sessionStore.trigger.sessionInteractionRemoved({ sessionId: createdSession.id });
    vi.mocked(fetchSessionById).mockImplementation(async id => ({ ...createdSession, id }));
  });

  afterEach(() => {
    act(() => resetProfileViews());
    vi.restoreAllMocks();
  });

  it("useCreateSession seeds detail without replacing infinite list caches", async () => {
    void act(() => setProfileView({ kind: "profile", profile: "open-design" }));
    vi.mocked(createSession).mockResolvedValue(createdSession);

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const allSessions = sessionListCache([staleCreatedSession, existingSession]);
    const workspaceSessions = sessionListCache([existingSession]);
    const otherWorkspaceSessions = sessionListCache([otherWorkspaceSession]);
    queryClient.setQueryData(sessionKeys.list(), allSessions);
    queryClient.setQueryData(sessionKeys.list({ workspace_id: "ws_alpha" }), workspaceSessions);
    queryClient.setQueryData(sessionKeys.list({ workspace_id: "ws_beta" }), otherWorkspaceSessions);
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    const { result } = renderHook(() => useCreateSession(), {
      wrapper: createWrapper(queryClient),
    });

    await act(async () => {
      await result.current.mutateAsync({
        agent_name: createdSession.agent_name,
        workspace: createdSession.workspace_id,
      });
    });

    // The acting profile rides the create call: omitting it would file every
    // web-created session into `default` regardless of the active profile.
    expect(createSession).toHaveBeenCalledWith(
      {
        agent_name: createdSession.agent_name,
        workspace: createdSession.workspace_id,
      },
      "open-design"
    );
    expect(queryClient.getQueryData(sessionKeys.detail(WORKSPACE_ID, createdSession.id))).toEqual(
      createdSession
    );
    expect(queryClient.getQueryData(sessionKeys.list())).toEqual(allSessions);
    expect(queryClient.getQueryData(sessionKeys.list({ workspace_id: "ws_alpha" }))).toEqual(
      workspaceSessions
    );
    expect(queryClient.getQueryData(sessionKeys.list({ workspace_id: "ws_beta" }))).toEqual(
      otherWorkspaceSessions
    );
    expect(
      queryClient.getQueryState(sessionKeys.list({ workspace_id: WORKSPACE_ID }))?.isInvalidated
    ).toBe(true);
    expect(
      queryClient.getQueryState(sessionKeys.list({ workspace_id: "ws_beta" }))?.isInvalidated
    ).toBe(false);
    expect(invalidateSpy).toHaveBeenNthCalledWith(1, {
      queryKey: sessionKeys.detail(WORKSPACE_ID, createdSession.id),
    });
    expect(invalidateSpy).toHaveBeenNthCalledWith(
      2,
      {
        queryKey: sessionKeys.workspaceLists(WORKSPACE_ID),
      },
      { cancelRefetch: false }
    );
  });

  it("Should announce the project and profile after aggregate session creation", async () => {
    void act(() => setProfileView({ kind: "aggregate" }));
    vi.mocked(createSession).mockResolvedValue(createdSession);
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const { result } = renderHook(() => useCreateSession(), {
      wrapper: createWrapper(queryClient),
    });

    await act(async () => {
      await result.current.mutateAsync({ workspace: WORKSPACE_ID });
    });

    expect(createSession).toHaveBeenCalledWith({ workspace: WORKSPACE_ID }, "default");
    expect(notifyUser).toHaveBeenCalledExactlyOnceWith({
      message: "Session started in alpha · default",
      tone: "success",
    });
  });

  it("Should file the session into the picked profile instead of the acting one", async () => {
    vi.mocked(createSession).mockResolvedValue(createdSession);
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const { result } = renderHook(() => useCreateSession(), {
      wrapper: createWrapper(queryClient),
    });

    await act(async () => {
      await result.current.mutateAsync({ workspace: WORKSPACE_ID, profile: "marketing" });
    });

    expect(createSession).toHaveBeenCalledWith({ workspace: WORKSPACE_ID }, "marketing");
  });

  // Invariant: New session with same setup creates an empty session (no parent, no lineage, so no
  // carried history) with the source's project, worktree, agent, folder and profile, saves the
  // runtime the source's composer shows as the new session's next-prompt runtime, then lands it.
  describe("new session with same setup", () => {
    const source: SessionPayload = {
      ...existingSession,
      agent_name: "reviewer",
      profile_name: "marketing",
      worktree_id: "wt-feature",
      folder_id: "folder-reviews",
      runtime: {
        status: "ready",
        effective: { provider: "claude", model: "opus", reasoning_effort: "low" },
        requested: { provider: "codex", model: "gpt-5", reasoning_effort: "high", speed: "fast" },
        selection_revision: 4,
      },
    };

    function renderSameSetup(queryClient: QueryClient) {
      return renderHook(() => useSessionSameSetup(), { wrapper: createWrapper(queryClient) });
    }

    beforeEach(() => {
      // The action reads the source again for its current folder; by default nothing moved.
      vi.mocked(fetchSession).mockResolvedValue(source);
    });

    it("Should create an empty session with the source's setup and land it", async () => {
      const created = { ...createdSession, id: "sess-fresh" };
      const withRuntime = { ...created, name: "Runtime saved" };
      vi.mocked(createSession).mockResolvedValue(created);
      vi.mocked(setSessionRuntime).mockResolvedValue(withRuntime);
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      const land = vi.fn();
      const { result } = renderSameSetup(queryClient);

      act(() => result.current.start(source, land));

      await waitFor(() => expect(land).toHaveBeenCalledExactlyOnceWith(withRuntime));
      expect(createSession).toHaveBeenCalledExactlyOnceWith(
        {
          agent_name: "reviewer",
          workspace: WORKSPACE_ID,
          worktree: "wt-feature",
          folder_id: "folder-reviews",
        },
        "marketing"
      );
      expect(setSessionRuntime).toHaveBeenCalledExactlyOnceWith(WORKSPACE_ID, "sess-fresh", {
        expected_revision: 0,
        runtime: { provider: "codex", model: "gpt-5", reasoning_effort: "high", speed: "fast" },
      });
      expect(queryClient.getQueryData(sessionKeys.detail(WORKSPACE_ID, "sess-fresh"))).toEqual(
        withRuntime
      );
    });

    it("Should copy the runtime the source composer shows: its saved selection first", async () => {
      vi.mocked(createSession).mockResolvedValue(createdSession);
      vi.mocked(setSessionRuntime).mockResolvedValue(createdSession);
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      const land = vi.fn();
      const { result } = renderSameSetup(queryClient);
      const picked: SessionPayload = {
        ...source,
        runtime: { ...source.runtime, selected: { provider: "claude", model: "sonnet" } },
      };

      act(() => result.current.start(picked, land));

      await waitFor(() => expect(land).toHaveBeenCalledOnce());
      expect(setSessionRuntime).toHaveBeenCalledExactlyOnceWith(WORKSPACE_ID, createdSession.id, {
        expected_revision: 0,
        runtime: { provider: "claude", model: "sonnet" },
      });
    });

    it("Should still land the session when its runtime can't be saved", async () => {
      vi.mocked(createSession).mockResolvedValue(createdSession);
      vi.mocked(setSessionRuntime).mockRejectedValue(new Error("model unavailable"));
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      const land = vi.fn();
      const { result } = renderSameSetup(queryClient);

      act(() => result.current.start(source, land));

      await waitFor(() => expect(land).toHaveBeenCalledExactlyOnceWith(createdSession));
      expect(toast.error).toHaveBeenCalledWith(sessionSameSetupRuntimeFailed(), {
        description: "model unavailable",
      });
    });

    // A window's cached detail can predate a folder move, so the folder comes from a fresh read.
    it("Should place the session in the folder that holds the source now", async () => {
      vi.mocked(fetchSession).mockResolvedValue({ ...source, folder_id: "folder-moved" });
      vi.mocked(createSession).mockResolvedValue(createdSession);
      vi.mocked(setSessionRuntime).mockResolvedValue(createdSession);
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      const land = vi.fn();
      const { result } = renderSameSetup(queryClient);
      const { folder_id: _cachedWithoutFolder, ...windowDetail } = source;

      act(() => result.current.start(windowDetail, land));

      await waitFor(() => expect(land).toHaveBeenCalledOnce());
      expect(fetchSession).toHaveBeenCalledExactlyOnceWith(WORKSPACE_ID, source.id);
      expect(createSession).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ folder_id: "folder-moved" }),
        "marketing"
      );
    });

    // An omitted folder_id on a successful read is the workspace root; a failed read is unknown.
    it("Should start at the root when the source has left its folder since the window loaded", async () => {
      const { folder_id: _movedToRoot, ...atRoot } = source;
      vi.mocked(fetchSession).mockResolvedValue(atRoot);
      vi.mocked(createSession).mockResolvedValue(createdSession);
      vi.mocked(setSessionRuntime).mockResolvedValue(createdSession);
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      const land = vi.fn();
      const { result } = renderSameSetup(queryClient);

      act(() => result.current.start(source, land));

      await waitFor(() => expect(land).toHaveBeenCalledOnce());
      expect(createSession).toHaveBeenCalledExactlyOnceWith(
        expect.not.objectContaining({ folder_id: expect.anything() }),
        "marketing"
      );
    });

    it("Should keep the folder it knows when the source can't be read again", async () => {
      vi.mocked(fetchSession).mockRejectedValue(new Error("database is locked"));
      vi.mocked(createSession).mockResolvedValue(createdSession);
      vi.mocked(setSessionRuntime).mockResolvedValue(createdSession);
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      const land = vi.fn();
      const { result } = renderSameSetup(queryClient);

      act(() => result.current.start(source, land));

      await waitFor(() => expect(land).toHaveBeenCalledOnce());
      expect(createSession).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ folder_id: "folder-reviews" }),
        "marketing"
      );
    });

    it("Should start one session when asked twice before the first finishes", async () => {
      vi.mocked(createSession).mockResolvedValue(createdSession);
      vi.mocked(setSessionRuntime).mockResolvedValue(createdSession);
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      const land = vi.fn();
      const { result } = renderSameSetup(queryClient);

      act(() => {
        result.current.start(source, land);
        result.current.start(source, land);
      });

      await waitFor(() => expect(land).toHaveBeenCalledOnce());
      expect(createSession).toHaveBeenCalledOnce();
    });

    it("Should land nothing and say why when the session can't be created", async () => {
      vi.mocked(createSession).mockRejectedValue(new Error("worktree is gone"));
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      const land = vi.fn();
      const { result } = renderSameSetup(queryClient);

      act(() => result.current.start(source, land));

      await waitFor(() => expect(toast.error).toHaveBeenCalledWith("worktree is gone"));
      expect(land).not.toHaveBeenCalled();
      expect(setSessionRuntime).not.toHaveBeenCalled();
    });
  });

  it("useClearSessionConversation publishes an empty transcript after commit without touching drafts", async () => {
    let resolveClear!: (session: typeof createdSession) => void;
    const clearResult = new Promise<typeof createdSession>(resolve => {
      resolveClear = resolve;
    });
    vi.mocked(clearSessionConversation).mockReturnValue(clearResult);

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    queryClient.setQueryData(sessionKeys.detail(WORKSPACE_ID, createdSession.id), createdSession);
    queryClient.setQueryData(
      sessionKeys.transcript(WORKSPACE_ID, createdSession.id),
      transcriptCache()
    );
    queryClient.setQueryData(sessionKeys.history(WORKSPACE_ID, createdSession.id), [
      { id: "turn-1" },
    ]);
    sessionStore.trigger.composerDraftChanged({ sessionId: createdSession.id, text: "keep me" });

    const { result } = renderHook(() => useClearSessionConversation(), {
      wrapper: createWrapper(queryClient),
    });

    let mutation: Promise<typeof createdSession>;
    await act(async () => {
      mutation = result.current.mutateAsync(createdSession.id);
    });
    await waitFor(() => expect(clearSessionConversation).toHaveBeenCalled());
    expect(
      queryClient.getQueryData(sessionKeys.transcript(WORKSPACE_ID, createdSession.id))
    ).toEqual(transcriptCache());
    expect(queryClient.getQueryData(sessionKeys.history(WORKSPACE_ID, createdSession.id))).toEqual([
      { id: "turn-1" },
    ]);
    await act(async () => {
      resolveClear(createdSession);
      await mutation;
    });

    expect(clearSessionConversation).toHaveBeenCalledWith(WORKSPACE_ID, createdSession.id);
    expect(queryClient.getQueryData(sessionKeys.detail(WORKSPACE_ID, createdSession.id))).toEqual(
      createdSession
    );
    expect(
      queryClient.getQueryData(sessionKeys.transcript(WORKSPACE_ID, createdSession.id))
    ).toEqual({ pages: [], pageParams: [] });
    expect(queryClient.getQueryData(sessionKeys.history(WORKSPACE_ID, createdSession.id))).toEqual(
      []
    );
    expect(sessionStore.getSnapshot().context.drafts[createdSession.id]).toBe("keep me");
    expect(
      queryClient.getQueryState(sessionKeys.detail(WORKSPACE_ID, createdSession.id))?.isInvalidated
    ).toBe(true);
  });

  it("useClearSessionConversation preserves cached conversation on failure", async () => {
    vi.mocked(clearSessionConversation).mockRejectedValue(new Error("clear failed"));

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    queryClient.setQueryData(sessionKeys.detail(WORKSPACE_ID, createdSession.id), createdSession);

    const transcriptSnapshot = transcriptCache();
    const historySnapshot = [{ id: "turn-1" }];
    queryClient.setQueryData(
      sessionKeys.transcript(WORKSPACE_ID, createdSession.id),
      transcriptSnapshot
    );
    queryClient.setQueryData(sessionKeys.history(WORKSPACE_ID, createdSession.id), historySnapshot);
    sessionStore.trigger.composerDraftChanged({ sessionId: createdSession.id, text: "keep me" });

    const { result } = renderHook(() => useClearSessionConversation(), {
      wrapper: createWrapper(queryClient),
    });

    await act(async () => {
      await expect(result.current.mutateAsync(createdSession.id)).rejects.toThrow("clear failed");
    });

    expect(
      queryClient.getQueryData(sessionKeys.transcript(WORKSPACE_ID, createdSession.id))
    ).toEqual(transcriptSnapshot);
    expect(queryClient.getQueryData(sessionKeys.history(WORKSPACE_ID, createdSession.id))).toEqual(
      historySnapshot
    );
    expect(sessionStore.getSnapshot().context.drafts[createdSession.id]).toBe("keep me");
  });

  it.each([false, true])(
    "useSessionRewind preserves its owner and fence across refetch failure (%s)",
    async failRefetch => {
      const owner = { ...createdSession, profile_name: "design-renamed" };
      vi.mocked(fetchSession).mockResolvedValue(owner);
      vi.mocked(rewindSession).mockResolvedValue({
        rewind: { draft_text: "Return to this request." },
        session: owner,
      });
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      queryClient.setQueryData(sessionKeys.detail(WORKSPACE_ID, createdSession.id), createdSession);
      const freshTranscript = transcriptCache("message-rewound");
      const fetchInfiniteQuery = vi
        .spyOn(queryClient, "fetchInfiniteQuery")
        .mockResolvedValue(freshTranscript);
      const cachedTranscript = transcriptCache("message-001");
      queryClient.setQueryData(sessionKeys.transcript(WORKSPACE_ID, createdSession.id), {
        ...cachedTranscript,
        pages: [
          {
            ...cachedTranscript.pages[0]!,
            epoch: 3,
            generation: 7,
            max_sequence: 19,
          },
        ],
      });

      const { result } = renderHook(() => useSessionRewind(WORKSPACE_ID), {
        wrapper: createWrapper(queryClient),
      });
      const controller = new AbortController();
      if (failRefetch) {
        fetchInfiniteQuery.mockRejectedValueOnce(new Error("refetch failed"));
        await act(async () => {
          await expect(
            result.current.mutateAsync({
              idempotencyKey: "rewind-idempotency-001",
              messageId: "message-001",
              sessionId: createdSession.id,
              signal: controller.signal,
            })
          ).rejects.toThrow("refetch failed");
        });
        expect(
          queryClient.getQueryData(sessionKeys.transcript(WORKSPACE_ID, createdSession.id))
        ).toBeUndefined();
      }

      const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
      await act(async () => {
        await result.current.mutateAsync({
          idempotencyKey: "rewind-idempotency-001",
          messageId: "message-001",
          sessionId: createdSession.id,
          signal: controller.signal,
        });
      });

      if (failRefetch)
        expect(vi.mocked(rewindSession).mock.calls[1]?.[3]).toEqual(
          vi.mocked(rewindSession).mock.calls[0]?.[3]
        );
      expect(invalidateSpy).toHaveBeenCalledWith({
        queryKey: sessionKeys.checkpointsRoot(WORKSPACE_ID, createdSession.id),
      });
      expect(invalidateSpy).toHaveBeenCalledWith({
        queryKey: sessionKeys.rewindPreviewRoot(WORKSPACE_ID, createdSession.id),
      });
      // The rewind cancels an open clarification; its dock must not keep the stale projection.
      expect(invalidateSpy).toHaveBeenCalledWith({
        queryKey: sessionKeys.clarifications(WORKSPACE_ID, createdSession.id),
        exact: true,
      });
      expect(rewindSession).toHaveBeenCalledWith(
        WORKSPACE_ID,
        createdSession.id,
        owner.profile_name,
        {
          expected_epoch: 3,
          expected_generation: 7,
          expected_max_sequence: 19,
          idempotency_key: "rewind-idempotency-001",
          message_id: "message-001",
        },
        controller.signal
      );
      expect(queryClient.getQueryData(sessionKeys.detail(WORKSPACE_ID, createdSession.id))).toEqual(
        owner
      );
      expect(
        queryClient.getQueryData(sessionKeys.transcript(WORKSPACE_ID, createdSession.id))
      ).toBeUndefined();
      expect(fetchInfiniteQuery).toHaveBeenCalledWith(
        expect.objectContaining({
          queryKey: sessionKeys.transcript(WORKSPACE_ID, createdSession.id),
        })
      );
    }
  );

  // Invariant: message text that a rewind, a clear or a delete removes leaves the cached searches of
  // its computer, so an immediate repeat asks the daemon. The other computers keep their answers.
  it.each([
    [
      "rewind",
      () => {
        const { mutateAsync } = useSessionRewind(WORKSPACE_ID);
        return (): Promise<unknown> =>
          mutateAsync({
            idempotencyKey: "rewind-search",
            messageId: "message-001",
            sessionId: createdSession.id,
            signal: new AbortController().signal,
          });
      },
    ],
    [
      "clear",
      () => {
        const { mutateAsync } = useClearSessionConversation();
        return (): Promise<unknown> => mutateAsync(createdSession.id);
      },
    ],
    [
      "delete",
      () => {
        const { mutateAsync } = useDeleteSession();
        return (): Promise<unknown> => mutateAsync(createdSession);
      },
    ],
  ] as const)(
    "Should forget the cached searches of its computer after a %s",
    async (_name, removal) => {
      vi.mocked(fetchSession).mockResolvedValue(createdSession);
      vi.mocked(clearSessionConversation).mockResolvedValue(createdSession);
      vi.mocked(deleteSession).mockResolvedValue(undefined);
      vi.mocked(rewindSession).mockResolvedValue({
        rewind: { draft_text: "" },
        session: createdSession,
      });
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      vi.spyOn(queryClient, "fetchInfiniteQuery").mockResolvedValue(transcriptCache());
      queryClient.setQueryData(
        sessionKeys.transcript(WORKSPACE_ID, createdSession.id),
        transcriptCache("message-001")
      );
      const readsOf = (keys: ReturnType<typeof sessionKeys.forComputer>) => [
        keys.search({ q: "existing" }),
        keys.searchPreview({ session_id: createdSession.id, q: "existing" }),
      ];
      const own = readsOf(sessionKeys.forComputer());
      const linked = readsOf(sessionKeys.forComputer("cmp_studio"));
      for (const key of [...own, ...linked]) queryClient.setQueryData(key, { messages: [] });

      const { result } = renderHook(removal, { wrapper: createWrapper(queryClient) });
      await act(async () => {
        await result.current();
      });

      expect(own.map(key => queryClient.getQueryData(key))).toEqual([undefined, undefined]);
      expect(linked.map(key => queryClient.getQueryData(key))).toEqual([
        { messages: [] },
        { messages: [] },
      ]);
    }
  );

  // Invariant: a definite rewind refusal releases its stale fence, so the retry reads the current
  // transcript; an unknown outcome replays the exact request.
  it.each([
    [409, true],
    [503, false],
  ])(
    "useSessionRewind retried after a %s answer rereads the fence: %s",
    async (status, rereads) => {
      vi.mocked(fetchSession).mockResolvedValue(createdSession);
      vi.mocked(rewindSession)
        .mockRejectedValueOnce(new SessionApiError("rewind failed", status, createdSession.id))
        .mockResolvedValueOnce({
          rewind: { draft_text: "Return to this request." },
          session: createdSession,
        });
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      vi.spyOn(queryClient, "fetchInfiniteQuery").mockResolvedValue(
        transcriptCache("message-rewound")
      );
      const setFence = (max_sequence: number) => {
        const cached = transcriptCache("message-001");
        queryClient.setQueryData(sessionKeys.transcript(WORKSPACE_ID, createdSession.id), {
          ...cached,
          pages: [{ ...cached.pages[0]!, epoch: 3, generation: 7, max_sequence }],
        });
      };
      setFence(19);
      const { result } = renderHook(() => useSessionRewind(WORKSPACE_ID), {
        wrapper: createWrapper(queryClient),
      });
      const variables = {
        idempotencyKey: "rewind-idempotency-001",
        messageId: "message-001",
        sessionId: createdSession.id,
        signal: new AbortController().signal,
      };
      await act(async () => {
        await expect(result.current.mutateAsync(variables)).rejects.toThrow("rewind failed");
      });
      setFence(23);
      await act(async () => {
        await result.current.mutateAsync(variables);
      });

      expect(vi.mocked(rewindSession).mock.calls[1]?.[3]).toMatchObject({
        expected_max_sequence: rereads ? 23 : 19,
        idempotency_key: "rewind-idempotency-001",
      });
    }
  );

  // Invariant: deletion ownership spans async host reconciliation, scoped to the target ID, and
  // a settled deletion stays attributed to the operator so its window retires quietly (#952).
  // Owner: session mutation cache; canonical suite: session actions.
  it.each([null, undefined, ""])(
    "deletes a User-owned session (%s) without touching project caches",
    async workspaceId => {
      const target = { ...createdSession, workspace_id: workspaceId } as SessionPayload;
      vi.mocked(deleteSession).mockResolvedValue(undefined);
      const client = new QueryClient();
      const userKey = sessionKeys.detail("@user", target.id);
      const projectKey = sessionKeys.detail(WORKSPACE_ID, target.id);
      const projectListKey = sessionKeys.workspaceLists(WORKSPACE_ID);
      client.setQueryData(projectListKey, { sessions: [createdSession] });
      client.setQueryData(userKey, target);
      client.setQueryData(projectKey, createdSession);
      const { result } = renderHook(() => useDeleteSession(), { wrapper: createWrapper(client) });
      await act(async () => {
        await result.current.mutateAsync(target);
      });
      expect(deleteSession).toHaveBeenCalledWith("@user", target.id, target.profile_name);
      expect(client.getQueryData(userKey)).toBeUndefined();
      expect(client.getQueryData(projectKey)).toEqual(createdSession);
      expect(client.getQueryState(projectKey)?.isInvalidated).toBe(false);
      expect(client.getQueryState(projectListKey)?.isInvalidated).toBe(false);
    }
  );

  it.each([null, undefined, ""])(
    "updates User lifecycle actions (%s) and refreshes their owner",
    async workspaceId => {
      const target = { ...createdSession, workspace_id: workspaceId } as SessionPayload;
      vi.mocked(renameSession).mockResolvedValue(target);
      vi.mocked(stopSession).mockResolvedValue({
        session_id: target.id,
        status: "stopped",
        state: "stopped",
        verified: true,
        escalated: false,
      });
      vi.mocked(archiveSession).mockResolvedValue(target);
      vi.mocked(unarchiveSession).mockResolvedValue(target);
      const client = new QueryClient();
      const userKey = sessionKeys.workspaceLists("@user");
      const aggregateKey = sessionKeys.workspaceLists("");
      const otherKey = sessionKeys.workspaceLists(WORKSPACE_ID);
      const { result } = renderHook(
        () => ({
          rename: useRenameSession(),
          stop: useStopSession(),
          archive: useArchiveSession(),
          restore: useUnarchiveSession(),
        }),
        { wrapper: createWrapper(client) }
      );
      for (const action of ["rename", "stop", "archive", "restore"] as const) {
        client.setQueryData(userKey, { sessions: [target] });
        client.setQueryData(aggregateKey, { sessions: [target] });
        client.setQueryData(otherKey, { sessions: [createdSession] });
        await act(async () => {
          await result.current[action].mutateAsync({ ...target, name: "Updated" });
        });
        expect(client.getQueryState(userKey)?.isInvalidated).toBe(true);
        expect(client.getQueryState(aggregateKey)?.isInvalidated).toBe(true);
        expect(client.getQueryState(otherKey)?.isInvalidated).toBe(false);
      }
      for (const adapter of [renameSession, stopSession, archiveSession, unarchiveSession]) {
        expect(vi.mocked(adapter).mock.calls[0]?.slice(0, 3)).toEqual([
          "@user",
          target.id,
          target.profile_name,
        ]);
      }
    }
  );

  it("tracks deletion until the host finishes retiring its windows", async () => {
    let retire!: () => void;
    const onDeleteSuccess = () =>
      new Promise<void>(resolve => {
        retire = resolve;
      });
    vi.mocked(deleteSession).mockResolvedValue(undefined);
    const client = new QueryClient();
    const { result } = renderHook(
      () => ({
        remove: useDeleteSession({ onDeleteSuccess }),
        pending: useSessionDeletionPending(createdSession.id),
        otherPending: useSessionDeletionPending("another-session"),
        deleted: useSessionDeletedByOperator(createdSession.id),
        otherDeleted: useSessionDeletedByOperator("another-session"),
      }),
      { wrapper: createWrapper(client) }
    );
    act(() => result.current.remove.mutate(createdSession));
    await waitFor(() => expect(retire).toBeTypeOf("function"));
    expect(result.current.pending).toBe(true);
    expect(result.current.otherPending).toBe(false);
    expect(result.current.deleted).toBe(false);
    act(() => retire());
    await waitFor(() => expect(result.current.pending).toBe(false));
    expect(result.current.deleted).toBe(true);
    expect(result.current.otherDeleted).toBe(false);
  });

  // Invariant: a subagent's child session deletes through its roster row in one request that
  // carries the confirmed tree and process answers; the session route is not called.
  // Owner: session delete mutation; canonical suite: session actions.
  it.each([
    {
      name: "tree and process answers",
      answers: { descendants: [createdSession], processes: "terminate" },
      options: { withChildren: true, processes: "terminate" },
    },
    {
      name: "process answer only",
      answers: { processes: "keep" },
      options: { processes: "keep" },
    },
    { name: "no answer", answers: {}, options: {} },
  ] as const)(
    "deletes a subagent's child session through its row with $name",
    async ({ answers, options }) => {
      vi.mocked(deleteSubagentOfChildSession).mockResolvedValueOnce(true);
      const target = {
        ...createdSession,
        id: "sess-subagent-child",
        lineage: {
          kind: "spawn" as const,
          spawn_role: "subagent" as const,
          parent_session_id: createdSession.id,
          root_session_id: createdSession.id,
          spawn_depth: 1,
          auto_stop_on_parent: false,
          notify_creator: false,
          spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
          permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
        },
      };
      const { result } = renderHook(() => useDeleteSession(), {
        wrapper: createWrapper(new QueryClient()),
      });
      await act(async () => {
        await result.current.mutateAsync({ ...target, ...answers });
      });

      expect(deleteSubagentOfChildSession).toHaveBeenCalledExactlyOnceWith(
        WORKSPACE_ID,
        createdSession.id,
        target.id,
        target.profile_name,
        undefined,
        options
      );
      expect(deleteSession).not.toHaveBeenCalled();
      expect(deleteSessionTree).not.toHaveBeenCalled();
    }
  );

  it("useDeleteSession removes cached session data and clears the draft", async () => {
    vi.mocked(deleteSession).mockImplementation(async () => {
      expect(sessionStore.getSnapshot().context.liveTailSuppressions[createdSession.id]).toBe(1);
    });

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const cancelSpy = vi.spyOn(queryClient, "cancelQueries");
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    const onDeleteSuccess = vi.fn();
    const globalKey = sessionKeys.list({ all_workspaces: true });
    const ownerKey = sessionKeys.list({ workspace_id: WORKSPACE_ID });
    const otherWorkspaceKey = sessionKeys.list({ workspace_id: "other-workspace" });
    const other = { ...createdSession, id: "other-session" };
    for (const key of [globalKey, ownerKey]) {
      queryClient.setQueryData(key, sessionListCache([createdSession, other]));
    }
    queryClient.setQueryData(otherWorkspaceKey, sessionListCache([other]));
    queryClient.setQueryData(sessionKeys.attentionSummary(), {});

    queryClient.setQueryData(sessionKeys.detail(WORKSPACE_ID, createdSession.id), createdSession);
    queryClient.setQueryData(
      sessionKeys.transcript(WORKSPACE_ID, createdSession.id),
      transcriptCache()
    );
    queryClient.setQueryData(sessionKeys.history(WORKSPACE_ID, createdSession.id), [
      { id: "turn-1" },
    ]);
    queryClient.setQueryData(sessionKeys.events(WORKSPACE_ID, createdSession.id), [
      { id: "event-1" },
    ]);
    queryClient.setQueryData(sessionKeys.byId(createdSession.id, "default"), createdSession);
    queryClient.setQueryData(
      sessionKeys.byId(createdSession.id, PROFILE_AGGREGATE),
      createdSession
    );
    sessionStore.trigger.composerDraftChanged({ sessionId: createdSession.id, text: "remove me" });
    const file = new File(["draft"], "draft.txt");
    recordComposerDraftAttachments(createdSession.id, [file]);
    retainComposerDraftUpload(WORKSPACE_ID, createdSession.id, file, new Promise(() => {}));

    const { result } = renderHook(() => useDeleteSession({ onDeleteSuccess }), {
      wrapper: createWrapper(queryClient),
    });

    await act(async () => {
      await result.current.mutateAsync(createdSession);
    });

    expect(composerDraftAttachmentFiles(createdSession.id)).toEqual([]);
    expect(retainedComposerDraftUpload(WORKSPACE_ID, createdSession.id, file)).toBeUndefined();
    expect(deleteSession).toHaveBeenCalledWith(
      WORKSPACE_ID,
      createdSession.id,
      createdSession.profile_name
    );
    expect(cancelSpy).toHaveBeenCalledWith({
      queryKey: sessionKeys.detail(WORKSPACE_ID, createdSession.id),
    });
    expect(cancelSpy).toHaveBeenCalledWith({
      queryKey: sessionKeys.byIdRoot(createdSession.id),
    });
    expect(
      queryClient.getQueryData(sessionKeys.detail(WORKSPACE_ID, createdSession.id))
    ).toBeUndefined();
    expect(
      queryClient.getQueryData(sessionKeys.transcript(WORKSPACE_ID, createdSession.id))
    ).toBeUndefined();
    expect(
      queryClient.getQueryData(sessionKeys.history(WORKSPACE_ID, createdSession.id))
    ).toBeUndefined();
    expect(
      queryClient.getQueryData(sessionKeys.events(WORKSPACE_ID, createdSession.id))
    ).toBeUndefined();
    expect(
      queryClient.getQueryData(sessionKeys.byId(createdSession.id, "default"))
    ).toBeUndefined();
    expect(
      queryClient.getQueryData(sessionKeys.byId(createdSession.id, PROFILE_AGGREGATE))
    ).toBeUndefined();
    expect(sessionStore.getSnapshot().context.drafts[createdSession.id]).toBeUndefined();
    expect(
      sessionStore.getSnapshot().context.liveTailSuppressions[createdSession.id]
    ).toBeUndefined();
    expect(onDeleteSuccess).toHaveBeenCalledOnce();
    expect(queryClient.getQueryState(globalKey)?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(sessionKeys.attentionSummary())?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(otherWorkspaceKey)?.isInvalidated).toBe(false);

    expect(queryClient.getQueryState(ownerKey)?.isInvalidated).toBe(true);
    // No view shows these lists, so no read takes the deleted row out of them.
    expect(cachedIds(queryClient, globalKey)).toEqual([other.id]);
    expect(cachedIds(queryClient, ownerKey)).toEqual([other.id]);
    expect(onDeleteSuccess.mock.invocationCallOrder[0]).toBeLessThan(
      invalidateSpy.mock.invocationCallOrder[0] ?? Number.POSITIVE_INFINITY
    );
  });

  // Invariant: deletion aborts concurrent queue reads; failed deletion re-reads durable state.
  // Owner: session mutation/query integration; HTTP transport is the unit I/O boundary.
  it("Should fence an in-flight queue read during deletion and reconcile after failure", async () => {
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    let queueSignal: AbortSignal | undefined;
    let finishStaleRead!: (value: SessionInputsResponse) => void;
    let failDelete!: (error: Error) => void;
    vi.mocked(fetchSessionInputs)
      .mockImplementationOnce((_workspace, _id, signal) => {
        queueSignal = signal;
        return new Promise(resolve => {
          finishStaleRead = resolve;
        });
      })
      .mockResolvedValue({ inputs: [] });
    vi.mocked(deleteSession).mockImplementation(
      () =>
        new Promise((_resolve, reject) => {
          failDelete = reject;
        })
    );
    const { result } = renderHook(
      () => ({
        queue: useSessionInputs(WORKSPACE_ID, createdSession.id, { sessionState: "active" }),
        deletion: useDeleteSession(),
      }),
      { wrapper: createWrapper(queryClient) }
    );
    await waitFor(() => expect(queueSignal).toBeDefined());
    act(() => result.current.deletion.mutate(createdSession));
    await waitFor(() => expect(deleteSession).toHaveBeenCalled());
    expect(queueSignal?.aborted).toBe(true);
    await act(async () => finishStaleRead({ inputs: [queuedInput] }));
    expect(result.current.queue.data?.inputs).not.toEqual([queuedInput]);
    expect(fetchSessionInputs).toHaveBeenCalledTimes(1);
    act(() => failDelete(new Error("Goal settlement failed")));
    await waitFor(() => expect(result.current.deletion.isError).toBe(true));
    await waitFor(() => expect(result.current.queue.data?.inputs).toEqual([]));
    expect(fetchSessionInputs).toHaveBeenCalledTimes(2);
    expect(
      sessionStore.getSnapshot().context.liveTailSuppressions[createdSession.id]
    ).toBeUndefined();
  });

  it("useDeleteSession preserves cached session data and drafts on failure", async () => {
    vi.mocked(deleteSession).mockRejectedValue(new Error("delete failed"));

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    queryClient.setQueryData(sessionKeys.detail(WORKSPACE_ID, createdSession.id), createdSession);

    const transcriptSnapshot = transcriptCache();
    const historySnapshot = [{ id: "turn-1" }];
    const eventsSnapshot = [{ id: "event-1" }];
    queryClient.setQueryData(
      sessionKeys.transcript(WORKSPACE_ID, createdSession.id),
      transcriptSnapshot
    );
    queryClient.setQueryData(sessionKeys.history(WORKSPACE_ID, createdSession.id), historySnapshot);
    queryClient.setQueryData(sessionKeys.events(WORKSPACE_ID, createdSession.id), eventsSnapshot);
    sessionStore.trigger.composerDraftChanged({ sessionId: createdSession.id, text: "keep me" });

    const { result } = renderHook(() => useDeleteSession(), {
      wrapper: createWrapper(queryClient),
    });

    await act(async () => {
      await expect(result.current.mutateAsync(createdSession)).rejects.toThrow("delete failed");
    });

    expect(queryClient.getQueryData(sessionKeys.detail(WORKSPACE_ID, createdSession.id))).toEqual(
      createdSession
    );
    expect(
      queryClient.getQueryData(sessionKeys.transcript(WORKSPACE_ID, createdSession.id))
    ).toEqual(transcriptSnapshot);
    expect(queryClient.getQueryData(sessionKeys.history(WORKSPACE_ID, createdSession.id))).toEqual(
      historySnapshot
    );
    expect(queryClient.getQueryData(sessionKeys.events(WORKSPACE_ID, createdSession.id))).toEqual(
      eventsSnapshot
    );
    expect(sessionStore.getSnapshot().context.drafts[createdSession.id]).toBe("keep me");
    expect(
      sessionStore.getSnapshot().context.liveTailSuppressions[createdSession.id]
    ).toBeUndefined();
  });

  it("useDeleteSession resolves before catalog reconciliation settles", async () => {
    vi.mocked(deleteSession).mockResolvedValue(undefined);
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    let releaseInvalidation!: () => void;
    const invalidation = new Promise<void>(resolve => {
      releaseInvalidation = resolve;
    });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries").mockReturnValue(invalidation);
    const { result } = renderHook(() => useDeleteSession(), {
      wrapper: createWrapper(queryClient),
    });

    let settled = false;
    let mutation!: Promise<void>;
    act(() => {
      mutation = result.current.mutateAsync(createdSession).then(() => {
        settled = true;
      });
    });

    await waitFor(() => expect(invalidateSpy).toHaveBeenCalled());
    await waitFor(() => expect(settled).toBe(true));
    releaseInvalidation();
    await act(async () => {
      await mutation;
    });
  });

  it("useRepairSession invalidates the owning session query tree after repair completes", async () => {
    vi.mocked(repairSession).mockResolvedValue({
      session_id: createdSession.id,
      issues: [],
      actions: [
        {
          code: "append_terminal_error",
          turn_id: "turn-1",
          event_id: "ev-repair-1",
          persisted: true,
        },
      ],
      persisted: true,
    });

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const detailKey = sessionKeys.detail(WORKSPACE_ID, createdSession.id);
    const catalogKey = sessionKeys.workspaceLists(WORKSPACE_ID);
    queryClient.setQueryData(detailKey, createdSession);
    queryClient.setQueryData(catalogKey, { sessions: [createdSession] });

    const { result } = renderHook(() => useRepairSession(), {
      wrapper: createWrapper(queryClient),
    });

    await act(async () => {
      await result.current.mutateAsync({
        id: createdSession.id,
        dry_run: true,
        force: true,
      });
    });

    expect(repairSession).toHaveBeenCalledWith(WORKSPACE_ID, createdSession.id, {
      dry_run: true,
      force: true,
    });
    expect(queryClient.getQueryState(detailKey)?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(catalogKey)?.isInvalidated).toBe(true);
  });

  it("Should reread the always-on owner lookups and session details after a detach", async () => {
    vi.mocked(clearSessionParent).mockResolvedValue(createdSession);
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    // An open descendant's owner walk ran through the session that is about to move (#2471).
    const ownerKey = computerQueryKey(undefined, "always-on-thread-owner", "sess-open-child");
    const movedKey = sessionKeys.byId(createdSession.id, "default");
    // The open descendant's detail carries the daemon-named thread main (R14).
    const openKey = sessionKeys.byId("sess-open-child", "default");
    queryClient.setQueryData(ownerKey, "ainst-triage");
    queryClient.setQueryData(movedKey, createdSession);
    queryClient.setQueryData(openKey, { ...createdSession, id: "sess-open-child" });

    const { result } = renderHook(() => useSessionReparent(), {
      wrapper: createWrapper(queryClient),
    });
    act(() => result.current.detach(createdSession));

    await waitFor(() => expect(queryClient.getQueryState(ownerKey)?.isInvalidated).toBe(true));
    expect(queryClient.getQueryState(movedKey)?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(openKey)?.isInvalidated).toBe(true);
  });

  it("archive and unarchive use the row owner across workspace and profile selection", async () => {
    const target = { ...createdSession, workspace_id: "ws-other", profile_name: "design" };
    vi.mocked(archiveSession).mockResolvedValue({
      ...target,
      archived_at: "2026-08-04T12:00:00Z",
    });
    vi.mocked(unarchiveSession).mockResolvedValue(target);
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const detailKey = sessionKeys.detail(target.workspace_id, target.id);
    const catalogKey = sessionKeys.workspaceLists(target.workspace_id);
    const selectedWorkspaceKey = sessionKeys.workspaceLists(WORKSPACE_ID);
    queryClient.setQueryData(selectedWorkspaceKey, { sessions: [createdSession] });
    const { result } = renderHook(
      () => ({ archive: useArchiveSession(), unarchive: useUnarchiveSession() }),
      { wrapper: createWrapper(queryClient) }
    );

    for (const action of [result.current.archive, result.current.unarchive]) {
      queryClient.setQueryData(detailKey, target);
      queryClient.setQueryData(catalogKey, { sessions: [target] });
      await act(async () => {
        await action.mutateAsync(target);
      });
      expect(queryClient.getQueryState(detailKey)?.isInvalidated).toBe(true);
      expect(queryClient.getQueryState(catalogKey)?.isInvalidated).toBe(true);
      expect(queryClient.getQueryState(selectedWorkspaceKey)?.isInvalidated).toBe(false);
    }

    expect(archiveSession).toHaveBeenCalledWith(
      target.workspace_id,
      target.id,
      target.profile_name,
      undefined,
      false
    );
    expect(unarchiveSession).toHaveBeenCalledWith(
      target.workspace_id,
      target.id,
      target.profile_name
    );
  });

  // Invariant: only the request-owning window waits, including a subagent archived implicitly.
  // Owner: session mutation lifetime; canonical suite: use-session-actions.
  it.each([false, true])(
    "keeps a subagent request owner pending while archiving its parent (tree=%s)",
    async includeChildren => {
      let resolveResponse!: (session: SessionPayload) => void;
      const response = new Promise<SessionPayload>(resolve => {
        resolveResponse = resolve;
      });
      vi.mocked(archiveSession).mockReturnValue(response);
      vi.mocked(archiveSessionTree).mockReturnValue(response);
      vi.mocked(fetchSessionById).mockResolvedValue(createdSession);
      const subagent = {
        ...createdSession,
        id: "subagent-session",
        lineage: {
          kind: "spawn" as const,
          spawn_role: "subagent" as const,
          parent_session_id: createdSession.id,
          root_session_id: createdSession.id,
          spawn_depth: 1,
          auto_stop_on_parent: false,
          notify_creator: false,
          spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
          permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
        },
      };
      const child = { ...createdSession, id: "child-session" };
      vi.mocked(listSessionDescendants).mockResolvedValue([subagent, child]);
      const ownerId = `session:${subagent.id}`;
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      const { result } = renderHook(
        () => ({
          lifecycle: useSessionLifecycleActions({ archiveRequestOwnerId: ownerId }),
          pending: useSessionArchivePending(ownerId),
          parentPending: useSessionArchivePending(`session:${createdSession.id}`),
          childPending: useSessionArchivePending(`session:${child.id}`),
          otherPending: useSessionArchivePending("other-window"),
        }),
        { wrapper: createWrapper(queryClient) }
      );
      act(() => result.current.lifecycle.actions.onArchive(createdSession));
      await waitFor(() => expect(result.current.lifecycle.processDialog.open).toBe(true));
      act(() =>
        result.current.lifecycle.processDialog.childSessions?.onIncludedChange(includeChildren)
      );
      act(() => result.current.lifecycle.processDialog.onChoose());
      await waitFor(() =>
        expect(includeChildren ? archiveSessionTree : archiveSession).toHaveBeenCalledOnce()
      );
      await waitFor(() => expect(result.current.pending).toBe(true));
      void act(() =>
        queryClient.setQueryData(sessionKeys.detail(WORKSPACE_ID, subagent.id), {
          ...subagent,
          archived_at: "2026-11-08T16:29:12Z",
        })
      );
      expect(result.current.pending).toBe(true);
      expect(result.current.parentPending).toBe(false);
      expect(result.current.childPending).toBe(false);
      expect(result.current.otherPending).toBe(false);
      await act(async () => {
        resolveResponse({ ...createdSession, archived_at: "2026-11-08T16:29:12Z" });
      });
      await waitFor(() => expect(result.current.pending).toBe(false));
    }
  );

  // Invariant: the internet state of the browser neither parks an action nor replays it later.
  // Owner: the shared query client; a parked Stop is its most harmful case.
  it("Should send a stop without internet and never send it again on reconnect", async () => {
    onTestFinished(() => onlineManager.setOnline(true));
    onlineManager.setOnline(false);
    const refused = new SessionApiError("Failed to stop session", 503);
    vi.mocked(stopSession).mockRejectedValue(refused);
    const { queryClient } = getContext();
    const { result } = renderHook(() => useStopSession(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => result.current.mutate(createdSession));
    await waitFor(() => expect(result.current.error).toBe(refused));
    expect(stopSession).toHaveBeenCalledTimes(1);

    await act(async () => {
      onlineManager.setOnline(true);
      await queryClient.resumePausedMutations();
    });
    expect(stopSession).toHaveBeenCalledTimes(1);
  });

  // Invariant: the view that asked can close while the daemon works, and the change still settles.
  // Owner: the archive mutation; a list row unmounts as soon as it leaves the list.
  it("Should finish an archive request after its hook unmounts", async () => {
    let answer!: (session: SessionPayload) => void;
    vi.mocked(archiveSession).mockImplementation(
      () =>
        new Promise(resolve => {
          answer = resolve;
        })
    );
    const queryClient = actionClient();
    const listKey = sessionKeys.list({ workspace_id: WORKSPACE_ID });
    queryClient.setQueryData(listKey, sessionListCache([createdSession]));
    const { result, unmount } = renderHook(() => useArchiveSession(), {
      wrapper: createWrapper(queryClient),
    });

    let mutation!: Promise<unknown>;
    act(() => {
      mutation = result.current.mutateAsync(createdSession);
    });
    await waitFor(() => expect(archiveSession).toHaveBeenCalledOnce());
    unmount();
    expect(vi.mocked(archiveSession).mock.calls[0]?.[3]).toBeUndefined();

    answer({ ...createdSession, archived_at: "2026-12-30T12:00:00Z" });
    await mutation;
    // No view shows this list, so no read replaces the row that it still had.
    await waitFor(() => expect(cachedIds(queryClient, listKey)).toEqual([]));
    expect(queryClient.getQueryState(listKey)?.isInvalidated).toBe(true);
    const departures = sessionDeparturesStore.getSnapshot().context.rows;
    expect(sessionIsLeaving(departures, createdSession)).toBe(false);
  });

  // Invariant: children are a daemon-counted, explicit choice; no children keeps one click,
  // and a selected child is never processed twice.
  // Owner: lifecycle confirmation hook; canonical suite: use-session-actions.
  describe("child sessions", () => {
    const child = { ...createdSession, id: "sess-child", name: "Child" };
    const treeClient = () => new QueryClient({ defaultOptions: { queries: { retry: false } } });

    beforeEach(() => {
      vi.mocked(fetchSessionById).mockResolvedValue(createdSession);
      vi.mocked(archiveSession).mockResolvedValue(createdSession);
      vi.mocked(deleteSession).mockResolvedValue(undefined);
      vi.mocked(archiveSessionTree).mockResolvedValue(createdSession);
    });

    it("archives in one click without children", async () => {
      vi.mocked(listSessionDescendants).mockResolvedValue([]);
      const { result } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(treeClient()),
      });
      act(() => result.current.actions.onArchive(createdSession));
      await waitFor(() => expect(archiveSession).toHaveBeenCalledTimes(1));
      expect(result.current.processDialog.open).toBe(false);
      expect(vi.mocked(archiveSession).mock.calls[0]).toHaveLength(5);
    });

    it("asks with children checked and sends the answer", async () => {
      vi.mocked(listSessionDescendants).mockResolvedValue([child]);
      const { result } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(treeClient()),
      });
      act(() => result.current.actions.onArchive(createdSession));
      await waitFor(() => expect(result.current.processDialog.open).toBe(true));
      expect(archiveSession).not.toHaveBeenCalled();
      expect(result.current.processDialog.childSessions).toMatchObject({
        count: 1,
        included: true,
      });
      act(() => result.current.processDialog.onChoose());
      await waitFor(() => expect(archiveSessionTree).toHaveBeenCalledTimes(1));
      expect(archiveSession).not.toHaveBeenCalled();
    });

    it("leaves children out when the operator unchecks them", async () => {
      vi.mocked(listSessionDescendants).mockResolvedValue([child]);
      const { result } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(treeClient()),
      });
      act(() => result.current.actions.onArchive(createdSession));
      await waitFor(() => expect(result.current.processDialog.open).toBe(true));
      act(() => result.current.processDialog.childSessions?.onIncludedChange(false));
      act(() => result.current.processDialog.onChoose());
      await waitFor(() => expect(archiveSession).toHaveBeenCalledTimes(1));
      expect(vi.mocked(archiveSession).mock.calls[0]).toHaveLength(5);
    });

    it("starts delete unchecked and covers a selected child through its parent", async () => {
      vi.mocked(listSessionDescendants).mockImplementation(async (_workspace, id) =>
        id === createdSession.id ? [child] : []
      );
      vi.mocked(fetchSessionById).mockImplementation(async (id: string) =>
        id === child.id ? child : createdSession
      );
      const { result } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(treeClient()),
      });
      act(() => result.current.actions.onDeleteMany?.([child, createdSession]));
      await waitFor(() =>
        expect(listSessionDescendants).toHaveBeenCalledWith(
          expect.anything(),
          createdSession.id,
          expect.anything(),
          expect.anything()
        )
      );
      // Both targets are selected, so no child is left to ask about.
      await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
      expect(result.current.deleteDialog.childSessions).toBeUndefined();
      act(() => result.current.deleteDialog.onConfirm());
      await waitFor(() => expect(result.current.deleteDialog.open).toBe(false));
      expect(
        vi
          .mocked(deleteSession)
          .mock.calls.map(call => call[1])
          .sort()
      ).toEqual([child.id, createdSession.id].sort());
    });

    it("counts a selected child as done when its parent's tree already took it", async () => {
      const grandchild = { ...createdSession, id: "sess-grandchild" };
      vi.mocked(deleteSessionTree).mockImplementation(async (_workspace, id) => {
        if (id === child.id)
          throw new SessionApiError("gone", 404, child.id, { code: "session_not_found" });
      });
      vi.mocked(listSessionDescendants).mockImplementation(async (_workspace, id) =>
        id === createdSession.id ? [child, grandchild] : []
      );
      vi.mocked(fetchSessionById).mockImplementation(async (id: string) =>
        id === child.id ? child : createdSession
      );
      const { result } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(treeClient()),
      });
      act(() => result.current.actions.onDeleteMany?.([child, createdSession]));
      await waitFor(() => expect(result.current.deleteDialog.childSessions?.pending).toBe(false));
      expect(result.current.deleteDialog.childSessions).toMatchObject({
        count: 1,
        included: false,
      });
      act(() => result.current.deleteDialog.childSessions?.onIncludedChange(true));
      act(() => result.current.deleteDialog.onConfirm());
      await waitFor(() => expect(result.current.deleteDialog.open).toBe(false));
      expect(vi.mocked(deleteSessionTree).mock.calls[0]?.[1]).toBe(createdSession.id);
      expect(deleteSession).not.toHaveBeenCalled();
    });

    // Invariant: a selected subagent whose child session sits anywhere in a selected session's
    // included tree goes with that tree delete. It sends no request of its own and is done once
    // the tree deletes, even when its direct parent is not selected.
    it("Should cover a selected subagent through a selected ancestor's included tree", async () => {
      const subagentChild = { ...createdSession, id: "sub-child" };
      vi.mocked(listSessionDescendants).mockImplementation(async (_workspace, id) =>
        id === createdSession.id ? [child, subagentChild] : []
      );
      vi.mocked(deleteSessionTree).mockResolvedValue(undefined);
      const scope = {
        workspaceId: createdSession.workspace_id ?? "",
        sessionId: child.id,
        profile: createdSession.profile_name,
      };
      const entry = {
        key: subagentSelectionKey(scope, "sub-1"),
        subagent: {
          id: "sub-1",
          origin: "delegated",
          status: "completed",
          child_session_id: subagentChild.id,
        } as SubagentView,
        scope,
      };
      const selectionChanged = vi.fn();
      const { result } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(treeClient()),
      });
      act(() => result.current.actions.onDeleteMany?.([createdSession], selectionChanged, [entry]));
      await waitFor(() => expect(result.current.deleteDialog.childSessions?.pending).toBe(false));
      act(() => result.current.deleteDialog.childSessions?.onIncludedChange(true));
      act(() => result.current.deleteDialog.onConfirm());
      await waitFor(() => expect(result.current.deleteDialog.open).toBe(false));

      expect(vi.mocked(deleteSessionTree).mock.calls.map(call => call[1])).toEqual([
        createdSession.id,
      ]);
      expect(deleteSubagent).not.toHaveBeenCalled();
      expect(selectionChanged).toHaveBeenLastCalledWith([]);
    });

    // Invariant: a tree delete that fails part way can take a covered subagent's parent, and with
    // it the subagent's roster row. That row is then deleted, not a Retry: only the root stays.
    it("Should count a subagent removed by a partial tree delete as deleted", async () => {
      const subagentChild = { ...createdSession, id: "sub-child" };
      vi.mocked(listSessionDescendants).mockImplementation(async (_workspace, id) =>
        id === createdSession.id ? [child, subagentChild] : []
      );
      vi.mocked(deleteSessionTree).mockRejectedValue(new Error("A tree member is busy"));
      vi.mocked(deleteSubagent).mockRejectedValue(
        new SessionApiError("Subagent not found", 404, undefined, { code: "subagent_not_found" })
      );
      const scope = {
        workspaceId: createdSession.workspace_id ?? "",
        sessionId: child.id,
        profile: createdSession.profile_name,
      };
      const entry = {
        key: subagentSelectionKey(scope, "sub-1"),
        subagent: {
          id: "sub-1",
          origin: "delegated",
          status: "completed",
          child_session_id: subagentChild.id,
        } as SubagentView,
        scope,
      };
      const selectionChanged = vi.fn();
      const { result } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(treeClient()),
      });
      act(() => result.current.actions.onDeleteMany?.([createdSession], selectionChanged, [entry]));
      await waitFor(() => expect(result.current.deleteDialog.childSessions?.pending).toBe(false));
      act(() => result.current.deleteDialog.childSessions?.onIncludedChange(true));
      act(() => result.current.deleteDialog.onConfirm());

      await waitFor(() => expect(selectionChanged).toHaveBeenCalled());
      expect(deleteSubagent).toHaveBeenCalledOnce();
      expect(result.current.deleteDialog.subagents?.results).toEqual([
        { id: entry.key, status: "done" },
      ]);
      expect(selectionChanged).toHaveBeenLastCalledWith([createdSession.id]);
      expect(result.current.deleteDialog.open).toBe(true);
    });

    it("counts a child's processes only while children are included, subagents too", async () => {
      const subagent = withSessionProcessSummary({
        ...createdSession,
        id: "sess-subagent",
        lineage: { ...createdSession.lineage, spawn_role: "subagent" },
      } as SessionPayload);
      vi.mocked(listSessionDescendants).mockResolvedValue([child, subagent]);
      const { result } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(treeClient()),
      });
      act(() => result.current.actions.onArchive(createdSession));
      await waitFor(() => expect(result.current.processDialog.open).toBe(true));
      expect(result.current.processDialog.childSessions?.count).toBe(1);
      expect(result.current.processDialog.processCount).toBeGreaterThan(0);
      act(() => result.current.processDialog.childSessions?.onIncludedChange(false));
      expect(result.current.processDialog.processCount).toBe(0);
    });

    it("ignores repeated delete clicks while the target is being prepared", async () => {
      let resolveTree!: (sessions: SessionPayload[]) => void;
      vi.mocked(listSessionDescendants).mockImplementation(
        () =>
          new Promise(resolve => {
            resolveTree = resolve;
          })
      );
      const { result } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(treeClient()),
      });
      act(() => {
        result.current.actions.onDelete(createdSession);
        result.current.actions.onDelete(createdSession);
      });
      expect(result.current.deleteDialog.open).toBe(false);
      await waitFor(() => expect(listSessionDescendants).toHaveBeenCalledOnce());
      await act(async () => resolveTree([]));
      await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
      expect(listSessionDescendants).toHaveBeenCalledOnce();
    });

    // UT-062 (US-010.AC-3): the delete line counts closed side chats, so the host reads them too.
    it("names the session's side chats, closed ones included, in a single delete", async () => {
      vi.mocked(fetchSessionSides).mockResolvedValue({ sides: [sideChatIdleFixture] });
      const { result } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(treeClient()),
      });
      act(() => result.current.actions.onDelete(createdSession));
      expect(result.current.deleteDialog.open).toBe(false);
      await waitFor(() => expect(result.current.deleteDialog.sideChats).toBe(true));
      expect(result.current.deleteDialog.open).toBe(true);
      expect(fetchSessionSides).toHaveBeenCalledWith(
        createdSession.workspace_id,
        createdSession.id,
        { archived: true },
        expect.anything(),
        "local"
      );
    });

    // Invariant: failed tree discovery blocks mutation and offers a retry with a fresh count.
    // Owner and canonical suite: session lifecycle action hooks.
    it.each(["archive", "delete"] as const)(
      "retries a failed child read before %s",
      async action => {
        vi.mocked(listSessionDescendants).mockRejectedValue(new Error("Read failed"));
        const { result } = renderHook(() => useSessionLifecycleActions(), {
          wrapper: createWrapper(treeClient()),
        });
        act(() =>
          action === "archive"
            ? result.current.actions.onArchive(createdSession)
            : result.current.actions.onDelete(createdSession)
        );
        const dialog = () =>
          action === "archive" ? result.current.processDialog : result.current.deleteDialog;
        await waitFor(() => expect(dialog().childSessions?.onRetryRead).toBeDefined());
        expect(dialog().open).toBe(true);
        expect(dialog().childSessions?.pending).toBe(true);
        if (action === "delete") expect(result.current.deleteDialog.childSessions?.count).toBe(0);
        act(() =>
          action === "archive"
            ? result.current.processDialog.onChoose()
            : result.current.deleteDialog.onConfirm()
        );
        expect(archiveSession).not.toHaveBeenCalled();
        expect(deleteSession).not.toHaveBeenCalled();
        vi.mocked(listSessionDescendants).mockResolvedValue([child]);
        act(() => dialog().childSessions?.onRetryRead?.());
        await waitFor(() => expect(dialog().childSessions?.pending).toBe(false));
        expect(dialog().childSessions?.count).toBe(1);
        act(() =>
          action === "archive"
            ? result.current.processDialog.onChoose()
            : result.current.deleteDialog.onConfirm()
        );
        await waitFor(() =>
          expect(action === "archive" ? archiveSessionTree : deleteSession).toHaveBeenCalledOnce()
        );
      }
    );

    // Invariant: a failed tree read never blocks a stop, because the daemon stops bound children.
    // Owner and canonical suite: session lifecycle action hooks.
    it("stops the session alone when its children cannot be read", async () => {
      vi.mocked(listSessionDescendants).mockRejectedValue(new Error("Read failed"));
      const { result } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(treeClient()),
      });
      act(() => result.current.actions.onStop(createdSession));
      await waitFor(() =>
        expect(result.current.processDialog.childSessions?.onRetryRead).toBeDefined()
      );
      act(() => result.current.processDialog.onChoose());
      expect(stopSession).not.toHaveBeenCalled();
      act(() => result.current.processDialog.onChoose(undefined, false));
      await waitFor(() => expect(stopSession).toHaveBeenCalledOnce());
      expect(result.current.processDialog.open).toBe(false);
    });

    it("notifies only the children the daemon actually archived", async () => {
      const stayed = { ...createdSession, id: "sess-stayed" };
      vi.mocked(listSessionDescendants).mockResolvedValue([child, stayed]);
      vi.mocked(fetchSessionById).mockImplementation(async (id: string) =>
        id === child.id
          ? { ...child, archived_at: "2026-11-01T00:00:00Z" }
          : { ...createdSession, id }
      );
      const onArchiveSuccess = vi.fn();
      const { result } = renderHook(() => useSessionLifecycleActions({ onArchiveSuccess }), {
        wrapper: createWrapper(treeClient()),
      });
      act(() => result.current.actions.onArchive(createdSession));
      await waitFor(() => expect(result.current.processDialog.open).toBe(true));
      act(() => result.current.processDialog.onChoose());
      await waitFor(() => expect(onArchiveSuccess).toHaveBeenCalledTimes(2));
      expect(onArchiveSuccess.mock.calls.map(call => call[0].id)).toEqual([
        createdSession.id,
        child.id,
      ]);
    });

    it("keeps its prepared child choice on background refetches and re-checks on confirm", async () => {
      vi.mocked(listSessionDescendants).mockResolvedValue([child]);
      const client = treeClient();
      const { result } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(client),
      });
      act(() => result.current.actions.onDelete(createdSession));
      await waitFor(() => expect(result.current.deleteDialog.childSessions?.pending).toBe(false));
      act(() => result.current.deleteDialog.childSessions?.onIncludedChange(true));
      vi.mocked(listSessionDescendants).mockResolvedValue([]);
      await act(() =>
        client.invalidateQueries({
          queryKey: sessionKeys.descendants(createdSession.id, createdSession.profile_name),
        })
      );
      expect(result.current.deleteDialog.childSessions?.count).toBe(1);
      act(() => result.current.deleteDialog.onConfirm());
      await waitFor(() => expect(deleteSession).toHaveBeenCalledTimes(1));
      expect(deleteSessionTree).not.toHaveBeenCalled();
    });

    // Invariant: confirm-time tree re-read prevents deleting unconfirmed children that spawned after open.
    // Owner: lifecycle confirmation hook; canonical suite: use-session-actions.
    it("re-asks on confirm when included child sessions grow after the dialog opens", async () => {
      const secondChild = { ...createdSession, id: "sess-child-2", name: "Second child" };
      const onDeleteSuccess = vi.fn();
      vi.mocked(deleteSessionTree).mockResolvedValue(undefined);
      vi.mocked(listSessionDescendants).mockResolvedValue([child]);
      const client = treeClient();
      const { result } = renderHook(() => useSessionLifecycleActions({ onDeleteSuccess }), {
        wrapper: createWrapper(client),
      });
      act(() => result.current.actions.onDelete(createdSession));
      await waitFor(() => expect(result.current.deleteDialog.childSessions?.pending).toBe(false));
      act(() => result.current.deleteDialog.childSessions?.onIncludedChange(true));

      vi.mocked(listSessionDescendants).mockResolvedValue([child, secondChild]);
      act(() => result.current.deleteDialog.onConfirm());
      await waitFor(() => expect(result.current.deleteDialog.childSessions?.count).toBe(2));
      expect(deleteSessionTree).not.toHaveBeenCalled();
      expect(deleteSession).not.toHaveBeenCalled();

      act(() => result.current.deleteDialog.onConfirm());
      await waitFor(() => expect(deleteSessionTree).toHaveBeenCalledOnce());
      await waitFor(() => expect(result.current.deleteDialog.open).toBe(false));
      expect(onDeleteSuccess.mock.calls.map(call => call[0].id)).toEqual([
        createdSession.id,
        child.id,
        secondChild.id,
      ]);
    });

    it("keeps readable bulk trees when another target fails and supports retrying a failed retry", async () => {
      const second = { ...createdSession, id: "sess-second", name: "Second target" };
      let secondFails = true;
      vi.mocked(fetchSessionById).mockImplementation(async id =>
        id === second.id ? second : createdSession
      );
      vi.mocked(listSessionDescendants).mockImplementation(async (_workspace, id) => {
        if (id === createdSession.id) return [child];
        if (secondFails) throw new Error("Tree unavailable");
        return [];
      });
      const client = treeClient();
      const { result } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(client),
      });

      act(() => result.current.actions.onDeleteMany?.([createdSession, second]));
      await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
      expect(result.current.deleteDialog.childSessions).toMatchObject({
        count: 1,
        pending: true,
      });
      expect(result.current.deleteDialog.childSessions?.onRetryRead).toBeDefined();

      act(() => result.current.deleteDialog.onConfirm());
      expect(deleteSession).not.toHaveBeenCalled();
      expect(deleteSessionTree).not.toHaveBeenCalled();

      // First retry also fails: retry remains available and confirm stays blocked.
      const callsBeforeRetry = vi.mocked(listSessionDescendants).mock.calls.length;
      act(() => result.current.deleteDialog.childSessions?.onRetryRead?.());
      await waitFor(() =>
        expect(vi.mocked(listSessionDescendants).mock.calls.length).toBeGreaterThan(
          callsBeforeRetry
        )
      );
      await waitFor(() =>
        expect(result.current.deleteDialog.childSessions?.onRetryRead).toBeDefined()
      );
      expect(result.current.deleteDialog.childSessions?.pending).toBe(true);

      secondFails = false;
      act(() => result.current.deleteDialog.childSessions?.onRetryRead?.());
      await waitFor(() => expect(result.current.deleteDialog.childSessions?.pending).toBe(false));
      expect(result.current.deleteDialog.childSessions?.count).toBe(1);
      expect(result.current.deleteDialog.childSessions?.onRetryRead).toBeUndefined();

      act(() => result.current.deleteDialog.onConfirm());
      await waitFor(() => expect(result.current.deleteDialog.open).toBe(false));
      expect(deleteSession).toHaveBeenCalledTimes(2);
    });

    it("cancels in-flight delete preparation when another lifecycle action starts", async () => {
      let resolveTree!: (sessions: SessionPayload[]) => void;
      vi.mocked(listSessionDescendants).mockImplementation(
        () =>
          new Promise(resolve => {
            resolveTree = resolve;
          })
      );
      const { result } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(treeClient()),
      });

      act(() => result.current.actions.onDelete(createdSession));
      await waitFor(() => expect(listSessionDescendants).toHaveBeenCalledOnce());

      act(() => result.current.actions.onRename(createdSession));
      expect(result.current.renameDialog.open).toBe(true);

      await act(async () => resolveTree([]));
      expect(result.current.deleteDialog.open).toBe(false);
    });
  });

  // Invariant: confirmation copy is prepared once and unaffected by later cache updates.
  // Owner: lifecycle confirmation hook; canonical suite: use-session-actions.
  it("freezes prepared session details against background query updates", async () => {
    const fresh = { ...createdSession, name: "Prepared session" };
    vi.mocked(fetchSessionById).mockResolvedValue(fresh);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(client),
    });
    act(() => result.current.actions.onDelete(createdSession));
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
    expect(result.current.deleteDialog.session?.name).toBe("Prepared session");
    void act(() =>
      client.setQueryData(
        sessionScopedDetailOptions(createdSession.id, { profile: createdSession.profile_name })
          .queryKey,
        { ...withSessionProcessSummary(fresh), name: "Background update" }
      )
    );
    expect(result.current.deleteDialog.session?.name).toBe("Prepared session");
    expect(result.current.deleteDialog.processCount).toBe(0);
    client.clear();
  });

  it("uses the fresh pre-delete read to surface a newly running process choice", async () => {
    const running = withSessionProcessSummary(createdSession);
    vi.mocked(fetchSessionById)
      .mockResolvedValueOnce(createdSession)
      .mockResolvedValueOnce(running)
      .mockResolvedValueOnce(running);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(client),
    });
    act(() => result.current.actions.onDelete(createdSession));
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
    expect(result.current.deleteDialog.processCount).toBe(0);

    act(() => result.current.deleteDialog.onConfirm());
    await waitFor(() => expect(result.current.deleteDialog.processCount).toBeGreaterThan(0));
    expect(deleteSession).not.toHaveBeenCalled();

    act(() => result.current.deleteDialog.onConfirm("keep"));
    await waitFor(() => expect(deleteSession).toHaveBeenCalledOnce());
    expect(vi.mocked(deleteSession).mock.calls[0]?.[4]).toBe("keep");
  });

  // Invariant: old zero-process details cannot suppress choices from a newer list/read.
  // Owner: lifecycle confirmation hook; canonical suite: use-session-actions.
  it("waits for delete preparation, retains the closed target, and refreshes before archiving", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const key = sessionScopedDetailOptions(createdSession.id, {
      profile: createdSession.profile_name,
    }).queryKey;
    const running = withSessionProcessSummary(createdSession);
    client.setQueryData(key, createdSession, { updatedAt: 1 });
    let resolveRead!: (session: SessionPayload) => void;
    vi.mocked(fetchSessionById).mockImplementation(
      () =>
        new Promise(resolve => {
          resolveRead = resolve;
        })
    );
    const { result, unmount } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(client),
    });
    act(() => result.current.actions.onDelete(running));
    expect(result.current.deleteDialog.open).toBe(false);
    expect(result.current.deleteDialog.session).toBeNull();
    await act(async () => resolveRead(running));
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
    expect(result.current.deleteDialog.session?.process_summary).toEqual(running.process_summary);
    act(() => result.current.deleteDialog.onOpenChange(false));
    expect(result.current.deleteDialog.open).toBe(false);
    expect(result.current.deleteDialog.session?.id).toBe(running.id);
    client.setQueryData(key, createdSession, { updatedAt: 1 });
    act(() => {
      void result.current.actions.onArchive(running);
    });
    expect(archiveSession).not.toHaveBeenCalled();
    await act(async () => resolveRead(running));
    await waitFor(() => expect(result.current.processDialog.processCount).toBe(3));
    expect(archiveSession).not.toHaveBeenCalled();
    unmount();
    client.clear();
  });

  it("does not archive when the current process detail cannot be read", async () => {
    vi.mocked(fetchSessionById).mockRejectedValue(new Error("Detail unavailable"));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result, unmount } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(client),
    });
    await act(async () => {
      await result.current.actions.onArchive(createdSession);
    });
    expect(archiveSession).not.toHaveBeenCalled();
    expect(toast.error).toHaveBeenCalledWith("Detail unavailable");
    unmount();
    client.clear();
  });

  it("archives a live session in one action by asking the daemon to stop it first", async () => {
    vi.mocked(archiveSession).mockImplementation(async (_workspaceId, id) => ({
      ...createdSession,
      id,
      state: "stopped",
      archived_at: "2026-08-04T12:00:00Z",
    }));
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const { result } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => result.current.actions.onArchive(createdSession));

    await waitFor(() =>
      expect(archiveSession).toHaveBeenCalledWith(
        createdSession.workspace_id,
        createdSession.id,
        createdSession.profile_name,
        undefined,
        true
      )
    );
  });

  // Invariant: archive asks what happens to running processes only while some run, and sends
  // the answer; a single choice covers every session of a bulk archive.
  it("asks before archiving sessions that left processes running and sends the answer", async () => {
    vi.mocked(archiveSession).mockImplementation(async (_workspaceId, id) => ({
      ...createdSession,
      id,
      state: "stopped",
      archived_at: "2026-08-04T12:00:00Z",
    }));
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const { result } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(queryClient),
    });
    const running = withSessionProcessSummary(createdSession);
    vi.mocked(fetchSessionById).mockImplementation(async id => ({ ...running, id }));

    queryClient.setQueryData(
      sessionScopedDetailOptions(createdSession.id, { profile: createdSession.profile_name })
        .queryKey,
      running
    );
    act(() => result.current.actions.onArchive(createdSession));
    expect(archiveSession).not.toHaveBeenCalled();
    await waitFor(() =>
      expect(result.current.processDialog).toMatchObject({
        open: true,
        action: "archive",
        sessionCount: 1,
        processCount: 3,
        ports: [5173, 8080, 9090],
      })
    );

    const readsBeforeSecondAction = vi.mocked(fetchSessionById).mock.calls.length;
    await act(async () => {
      result.current.actions.onArchive({ ...running, id: "sess_other" });
    });
    expect(fetchSessionById).toHaveBeenCalledTimes(readsBeforeSecondAction);
    expect(archiveSession).not.toHaveBeenCalled();
    act(() => result.current.processDialog.onChoose("terminate"));
    expect(result.current.processDialog.open).toBe(false);
    await waitFor(() =>
      expect(archiveSession).toHaveBeenCalledWith(
        createdSession.workspace_id,
        createdSession.id,
        createdSession.profile_name,
        undefined,
        true,
        "terminate"
      )
    );

    vi.mocked(archiveSession).mockClear();
    const second = { ...running, id: "sess-second" };
    act(() => result.current.actions.onArchiveMany?.([running, second]));
    await waitFor(() =>
      expect(result.current.processDialog).toMatchObject({ sessionCount: 2, processCount: 6 })
    );
    act(() => result.current.processDialog.onChoose("keep"));
    await waitFor(() => expect(archiveSession).toHaveBeenCalledTimes(2));
    for (const call of vi.mocked(archiveSession).mock.calls) expect(call[5]).toBe("keep");
  });

  // Invariant (#1052): a host hears every archive the daemon confirmed — single and batched —
  // and never a failed one, so the board drawer closes only on a real archive.
  it("reports each confirmed archive, single and batched, through onArchiveSuccess", async () => {
    vi.mocked(archiveSession).mockImplementation(async (_workspaceId, id) => {
      if (id === "sess-refused") throw new Error("Archive is unavailable");
      return { ...createdSession, id, state: "stopped", archived_at: "2026-08-04T12:00:00Z" };
    });
    const onArchiveSuccess = vi.fn();
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const { result } = renderHook(() => useSessionLifecycleActions({ onArchiveSuccess }), {
      wrapper: createWrapper(queryClient),
    });

    act(() => result.current.actions.onArchive(createdSession));
    await waitFor(() => expect(onArchiveSuccess).toHaveBeenCalledExactlyOnceWith(createdSession));

    const batch = [
      { ...createdSession, id: "sess-batch" },
      { ...createdSession, id: "sess-refused" },
    ];
    await act(async () => result.current.actions.onArchiveMany?.(batch));
    await waitFor(() => expect(onArchiveSuccess).toHaveBeenCalledTimes(2));
    expect(onArchiveSuccess).toHaveBeenLastCalledWith(batch[0]);
  });

  // Invariant: Move to Later always asks first and sends only what the operator typed; the
  // confirmed move is reported like an archive. Owning layer: lifecycle actions (this suite).
  it("moves a session to Later through its dialog and reports each confirmed move", async () => {
    vi.mocked(moveSessionToLater).mockImplementation(async (_workspaceId, id) => ({
      ...createdSession,
      id,
      state: "stopped",
      later: { parked_at: "2026-08-04T12:00:00Z", pending_messages: 0 },
    }));
    const onLaterSuccess = vi.fn();
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const detailKey = sessionKeys.detail(WORKSPACE_ID, createdSession.id);
    queryClient.setQueryData(detailKey, createdSession);
    const { result } = renderHook(() => useSessionLifecycleActions({ onLaterSuccess }), {
      wrapper: createWrapper(queryClient),
    });

    act(() => result.current.actions.onMoveToLater?.(createdSession));
    expect(moveSessionToLater).not.toHaveBeenCalled();
    expect(result.current.laterDialog).toMatchObject({ open: true, sessions: [createdSession] });

    act(() =>
      result.current.laterDialog.onConfirm({
        reason: "After the release",
        return_at: "2026-08-10T09:00:00Z",
      })
    );
    await waitFor(() => expect(onLaterSuccess).toHaveBeenCalledExactlyOnceWith(createdSession));
    expect(moveSessionToLater).toHaveBeenCalledWith(WORKSPACE_ID, createdSession.id, "default", {
      reason: "After the release",
      return_at: "2026-08-10T09:00:00Z",
    });
    expect(result.current.laterDialog.open).toBe(false);
    // An open window shows the stop and the move before a reread.
    await waitFor(() =>
      expect(queryClient.getQueryData(detailKey)).toMatchObject({
        state: "stopped",
        later: { parked_at: "2026-08-04T12:00:00Z" },
      })
    );
  });

  it.each([
    ["en", 1, "1 session marked as seen", "Couldn't mark 1 session as seen"],
    ["en", 2, "2 sessions marked as seen", "Couldn't mark 2 sessions as seen"],
    ["pt-BR", 1, "1 sessão marcada como vista", "Não foi possível marcar 1 sessão como vista"],
    ["pt-BR", 2, "2 sessões marcadas como vistas", "Não foi possível marcar 2 sessões como vistas"],
  ] as const)("counts in %s a batch of %d in its toast", (locale, count, done, failed) => {
    const report = (status: "done" | "failed") =>
      reportBatch(
        "mark-seen",
        ["session-a", "session-b"].slice(0, count).map(id => ({ id, status })),
        [],
        new Map(),
        undefined,
        undefined,
        locale
      );

    report("done");
    expect(toast.success).toHaveBeenCalledWith(done, { description: undefined });
    report("failed");
    expect(toast.error).toHaveBeenCalledWith(failed, expect.anything());
  });

  it("skips parked and subagent sessions in a bulk Move to Later and reports the batch once", async () => {
    vi.mocked(moveSessionToLater).mockImplementation(async (_workspaceId, id) => ({
      ...createdSession,
      id,
      state: "stopped",
      later: { parked_at: "2026-08-04T12:00:00Z", pending_messages: 0 },
    }));
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const { result } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(queryClient),
    });
    const parked = {
      ...createdSession,
      id: "sess-parked",
      later: { parked_at: "2026-08-01T12:00:00Z", pending_messages: 1 },
    };
    const child = {
      ...createdSession,
      id: "sess-child",
      lineage: {
        kind: "spawn" as const,
        spawn_role: "subagent" as const,
        parent_session_id: createdSession.id,
        root_session_id: createdSession.id,
        spawn_depth: 1,
        auto_stop_on_parent: false,
        notify_creator: false,
        spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
        permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
      },
    };

    act(() => result.current.actions.onMoveToLaterMany?.([createdSession, parked, child]));
    expect(result.current.laterDialog.sessions).toEqual([createdSession]);
    act(() => result.current.laterDialog.onConfirm({}));

    await waitFor(() =>
      expect(toast.success).toHaveBeenCalledWith("1 session moved to Later", {
        description: "2 skipped: 1 already in Later, 1 child session follows its parent.",
      })
    );
    expect(moveSessionToLater).toHaveBeenCalledTimes(1);
    expect(result.current.laterDialog.open).toBe(false);
  });

  // Invariant: a partly failed bulk Move to Later keeps its dialog open on the sessions
  // still to move, so a retry reuses the same form; it closes once every move landed.
  it("keeps the Move to Later dialog on the failed sessions after a partial bulk failure", async () => {
    const second = { ...createdSession, id: "sess-second" };
    vi.mocked(moveSessionToLater).mockImplementation(async (_workspaceId, id) => {
      if (id === second.id) throw new Error("stop timed out");
      return {
        ...createdSession,
        id,
        state: "stopped",
        later: { parked_at: "2026-08-04T12:00:00Z", pending_messages: 0 },
      };
    });
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const { result } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => result.current.actions.onMoveToLaterMany?.([createdSession, second]));
    act(() => result.current.laterDialog.onConfirm({ reason: "After the release" }));

    await waitFor(() => expect(toast.error).toHaveBeenCalled());
    await waitFor(() => expect(result.current.laterDialog.isMoving).toBe(false));
    expect(result.current.laterDialog).toMatchObject({ open: true, sessions: [second] });

    vi.mocked(moveSessionToLater).mockClear();
    vi.mocked(moveSessionToLater).mockImplementation(async (_workspaceId, id) => ({
      ...second,
      id,
      state: "stopped",
      later: { parked_at: "2026-08-04T12:05:00Z", pending_messages: 0 },
    }));
    act(() => result.current.laterDialog.onConfirm({ reason: "After the release" }));

    await waitFor(() => expect(result.current.laterDialog.open).toBe(false));
    expect(moveSessionToLater).toHaveBeenCalledExactlyOnceWith(WORKSPACE_ID, second.id, "default", {
      reason: "After the release",
    });
  });

  it("brings a parked session back from Later at once, without a dialog", async () => {
    const parked = {
      ...createdSession,
      state: "stopped" as const,
      later: { parked_at: "2026-08-01T12:00:00Z", pending_messages: 0 },
    };
    vi.mocked(resumeSessionFromLater).mockResolvedValue({ ...parked, later: null });
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const { result } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => result.current.actions.onBackFromLater?.(parked));
    await waitFor(() =>
      expect(resumeSessionFromLater).toHaveBeenCalledWith(WORKSPACE_ID, parked.id, "default", {})
    );
    expect(result.current.laterDialog.open).toBe(false);
  });

  it("reports a lifecycle action failure without showing a success notification", async () => {
    vi.mocked(archiveSession).mockRejectedValue(new Error("Archive is unavailable"));
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const { result } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => {
      result.current.actions.onArchive(createdSession);
    });

    await waitFor(() => {
      expect(toast.error).toHaveBeenCalledWith("Archive is unavailable");
    });
  });

  const archivedAt = "2026-08-04T12:00:00Z";
  const actionClient = () =>
    new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

  // Invariant: a single action locks its own row, from the read before it to the daemon's answer.
  // Other rows work side by side. Owner: lifecycle actions; canonical suite: this file.
  it("Should archive two rows side by side and lock only those rows", async () => {
    const first = { ...createdSession, id: "sess-first" };
    const second = { ...createdSession, id: "sess-second" };
    const reads = new Map<string, () => void>();
    vi.mocked(fetchSessionById).mockImplementation(
      id =>
        new Promise(resolve => {
          reads.set(id, () => resolve({ ...createdSession, id }));
        })
    );
    const answers = new Map<string, { resolve: () => void; reject: (error: Error) => void }>();
    vi.mocked(archiveSession).mockImplementation(
      (_workspaceId, id) =>
        new Promise((resolve, reject) => {
          answers.set(id, {
            resolve: () => resolve({ ...createdSession, id, archived_at: archivedAt }),
            reject,
          });
        })
    );
    const { result } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(actionClient()),
    });

    act(() => {
      result.current.actions.onArchive(first);
      result.current.actions.onArchive(second);
      result.current.actions.onArchive(first);
    });
    expect(result.current.actions.pendingSessionIds).toEqual([first.id, second.id]);
    expect(result.current.actions.pendingAction).toBeNull();
    await waitFor(() => expect(reads.size).toBe(2));
    await act(async () => {
      for (const read of reads.values()) read();
    });
    await waitFor(() => expect(answers.size).toBe(2));
    expect(archiveSession).toHaveBeenCalledTimes(2);
    await waitFor(() =>
      expect(result.current.actions.pendingSessionIds).toEqual([first.id, second.id])
    );

    // A row that works takes no second action, whatever the menu shows.
    act(() => result.current.actions.onRename(second));
    expect(result.current.renameDialog.open).toBe(false);

    await act(async () => answers.get(first.id)!.reject(new Error("Archive is unavailable")));
    await waitFor(() => expect(result.current.actions.pendingSessionIds).toEqual([second.id]));
    expect(toast.error).toHaveBeenCalledExactlyOnceWith("Archive is unavailable");
    await act(async () => answers.get(second.id)!.resolve());
    await waitFor(() => expect(result.current.actions.pendingSessionIds).toEqual([]));
    expect(toast.success).toHaveBeenCalledTimes(1);
  });

  it("Should ask about one row after the other when both need an answer", async () => {
    const running = withSessionProcessSummary(createdSession);
    vi.mocked(fetchSessionById).mockImplementation(async id => ({ ...running, id }));
    vi.mocked(archiveSession).mockImplementation(async (_workspaceId, id) => ({
      ...createdSession,
      id,
      archived_at: archivedAt,
    }));
    const { result } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(actionClient()),
    });

    act(() => {
      result.current.actions.onArchive({ ...running, id: "sess-first" });
      result.current.actions.onArchive({ ...running, id: "sess-second" });
    });
    // Both reads end before the first answer, so the second question waits behind the first.
    await waitFor(() => expect(result.current.actions.pendingSessionIds).toEqual([]));
    expect(result.current.processDialog).toMatchObject({ open: true, sessionCount: 1 });
    act(() => result.current.processDialog.onChoose("keep"));
    expect(result.current.processDialog.open).toBe(true);
    act(() => result.current.processDialog.onChoose("terminate"));
    expect(result.current.processDialog.open).toBe(false);
    await waitFor(() => expect(archiveSession).toHaveBeenCalledTimes(2));
    expect(vi.mocked(archiveSession).mock.calls.map(call => [call[1], call[5]])).toEqual([
      ["sess-first", "keep"],
      ["sess-second", "terminate"],
    ]);
  });

  // Invariant: Undo gives back what the archive took and nothing else, on the session's computer,
  // also after the window that archived it closed. Owner: lifecycle actions.
  it.each([undefined, "cmp_devbox"])(
    "Should restore an archived session and its children from Undo (computer=%s)",
    async computerId => {
      const parent: SessionPayload = {
        ...createdSession,
        id: "sess-parent",
        name: "Parent",
        badge: "running",
        ...(computerId ? { computerId } : {}),
      };
      const child = { ...createdSession, id: "sess-child", name: "Child" };
      const archivedBefore = { ...createdSession, id: "sess-before", archived_at: archivedAt };
      vi.mocked(listSessionDescendants).mockResolvedValue([child, archivedBefore]);
      let archived = false;
      vi.mocked(fetchSessionById).mockImplementation(async id => ({
        ...(id === parent.id ? parent : child),
        archived_at: archived ? archivedAt : null,
      }));
      vi.mocked(archiveSessionTree).mockImplementation(async () => {
        archived = true;
        return { ...parent, archived_at: archivedAt };
      });
      vi.mocked(unarchiveSession).mockImplementation(async (_workspaceId, id) => ({
        ...createdSession,
        id,
      }));
      const { result, unmount } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(actionClient()),
      });

      act(() => result.current.actions.onArchive(parent));
      await waitFor(() => expect(result.current.processDialog.open).toBe(true));
      act(() => result.current.processDialog.onChoose());
      await waitFor(() =>
        expect(toast.success).toHaveBeenCalledExactlyOnceWith("Archived Parent", {
          description: "Some sessions were running. Undo restores them stopped.",
          action: { label: "Undo", onClick: expect.any(Function) },
        })
      );
      const receipt = vi.mocked(toast.success).mock.calls[0]?.[1] as unknown as {
        action: { onClick: () => void };
      };
      unmount();

      act(() => receipt.action.onClick());
      await waitFor(() =>
        expect(toast.success).toHaveBeenLastCalledWith("2 sessions unarchived", {
          description: undefined,
        })
      );
      const target = computerId ? [undefined, computerId] : [];
      expect(vi.mocked(unarchiveSession).mock.calls).toEqual([
        [WORKSPACE_ID, parent.id, parent.profile_name, ...target],
        [WORKSPACE_ID, child.id, child.profile_name, ...target],
      ]);
    }
  );

  // Invariant: the row leaves at once, returns at once after a refusal, and after a success stays
  // out until a list read that started after the change. Owner: the archive mutation.
  it("Should keep an archived row out of the views until a newer list read lands", async () => {
    const queryClient = actionClient();
    const reads: (() => void)[] = [];
    const observer = new QueryObserver(queryClient, {
      queryKey: sessionKeys.workspaceLists(WORKSPACE_ID),
      queryFn: () =>
        new Promise<string>(resolve => {
          reads.push(() => resolve("read"));
        }),
    });
    onTestFinished(observer.subscribe(() => undefined));
    const leaving = (session: SessionPayload) =>
      sessionIsLeaving(sessionDeparturesStore.getSnapshot().context.rows, session);
    const answers: { resolve: () => void; reject: (error: Error) => void }[] = [];
    vi.mocked(archiveSession).mockImplementation(
      () =>
        new Promise((resolve, reject) => {
          answers.push({
            resolve: () => resolve({ ...createdSession, archived_at: archivedAt }),
            reject,
          });
        })
    );
    const { result } = renderHook(() => useArchiveSession(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => result.current.mutate(createdSession));
    await waitFor(() => expect(answers).toHaveLength(1));
    expect(leaving(createdSession)).toBe(true);
    await act(async () => answers[0]!.reject(new Error("Archive is unavailable")));
    await waitFor(() => expect(leaving(createdSession)).toBe(false));

    act(() => result.current.mutate(createdSession));
    await waitFor(() => expect(answers).toHaveLength(2));
    await act(async () => answers[1]!.resolve());
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    // The first list read started before the change, so its rows can still hold the session.
    expect(reads).toHaveLength(1);
    await act(async () => reads[0]!());
    await waitFor(() => expect(reads).toHaveLength(2));
    expect(leaving(createdSession)).toBe(true);
    // A row that already shows the archive is never held back.
    expect(leaving({ ...createdSession, archived_at: archivedAt })).toBe(false);
    await act(async () => reads[1]!());
    await waitFor(() => expect(leaving(createdSession)).toBe(false));
  });

  // Invariant: a catalog that the reread skips shows the confirmed state: the active list loses the
  // row, and a search that includes the archive keeps it. Owner: the settlement of a departure.
  it("Should keep an archived row in a search that includes the archive", async () => {
    vi.mocked(archiveSession).mockResolvedValue({ ...createdSession, archived_at: archivedAt });
    const queryClient = actionClient();
    const listKey = sessionKeys.list({ workspace_id: WORKSPACE_ID });
    const searchKey = sessionKeys.list({
      workspace_id: WORKSPACE_ID,
      q: "Created",
      archive: "include",
      later: "include",
    });
    const parked: SessionPayload = {
      ...createdSession,
      later: { parked_at: "2026-08-01T12:00:00Z", pending_messages: 0 },
    };
    for (const key of [listKey, searchKey]) {
      queryClient.setQueryData(key, sessionListCache([parked, existingSession]));
    }
    const { result } = renderHook(() => useArchiveSession(), {
      wrapper: createWrapper(queryClient),
    });

    await act(async () => {
      await result.current.mutateAsync(parked);
    });
    await waitFor(() => expect(cachedIds(queryClient, listKey)).toEqual([existingSession.id]));
    expect(cachedRows(queryClient, searchKey)).toEqual([
      { ...createdSession, archived_at: expect.any(String) },
      existingSession,
    ]);
  });

  // Invariant: a thread read lists a child with its parent, so an archive of the parent alone keeps
  // the parent as context while the child stays. Owner: the settlement of a departure.
  it("Should keep an archived parent as context for the child that stays", async () => {
    const child = { ...existingSession, tree_parent_session_id: createdSession.id };
    vi.mocked(archiveSession).mockResolvedValue({ ...createdSession, archived_at: archivedAt });
    const queryClient = actionClient();
    const threadKey = sessionKeys.list({
      workspace_id: WORKSPACE_ID,
      include_ancestors: true,
      ancestor_scope: "thread",
    });
    queryClient.setQueryData(threadKey, sessionListCache([createdSession, child]));
    const { result } = renderHook(() => useArchiveSession(), {
      wrapper: createWrapper(queryClient),
    });

    await act(async () => {
      await result.current.mutateAsync(createdSession);
    });
    await waitFor(() => expect(cachedIds(queryClient, threadKey)).toEqual([child.id]));
    const data = queryClient.getQueryData<InfiniteData<SessionsResponse, unknown>>(threadKey);
    expect(data?.pages[0]?.ancestors?.map(({ id }) => id)).toEqual([createdSession.id]);
  });

  // Invariant: a delete can take minutes, so the row leaves with the request. A refusal returns it.
  // Owner: the delete mutation.
  it("Should hide a row while its delete runs and return it after a refusal", async () => {
    let refuse!: (error: Error) => void;
    vi.mocked(deleteSession).mockImplementation(
      () =>
        new Promise((_resolve, reject) => {
          refuse = reject;
        })
    );
    const queryClient = actionClient();
    const listKey = sessionKeys.list({ workspace_id: WORKSPACE_ID });
    queryClient.setQueryData(listKey, sessionListCache([createdSession]));
    const leaving = () =>
      sessionIsLeaving(sessionDeparturesStore.getSnapshot().context.rows, createdSession);
    const { result } = renderHook(() => useDeleteSession(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => result.current.mutate(createdSession));
    await waitFor(() => expect(deleteSession).toHaveBeenCalledOnce());
    expect(leaving()).toBe(true);
    await act(async () => refuse(new Error("Delete is unavailable")));
    await waitFor(() => expect(leaving()).toBe(false));
    expect(cachedIds(queryClient, listKey)).toEqual([createdSession.id]);
  });

  // Invariant: a list that started to read before the stop cannot offer Stop again.
  // Owner: the stop mutation.
  it("Should show the confirmed stop at once and drop a list read that started before it", async () => {
    vi.mocked(stopSession).mockResolvedValue({
      session_id: createdSession.id,
      status: "stopping",
      state: "stopping",
      verified: false,
      escalated: false,
    });
    const queryClient = actionClient();
    const listKey = sessionKeys.list({ workspace_id: WORKSPACE_ID });
    const detailKey = sessionKeys.detail(WORKSPACE_ID, createdSession.id);
    queryClient.setQueryData(listKey, sessionListCache([createdSession]));
    queryClient.setQueryData(detailKey, createdSession);
    const reads: ((rows: SessionPayload[]) => void)[] = [];
    const observer = new QueryObserver(queryClient, {
      queryKey: listKey,
      queryFn: () =>
        new Promise<InfiniteData<SessionsResponse, unknown>>(resolve => {
          reads.push(rows => resolve(sessionListCache(rows)));
        }),
    });
    onTestFinished(observer.subscribe(() => undefined));
    await waitFor(() => expect(reads).toHaveLength(1));
    let readDetail!: () => void;
    // The detail also started to read before the stop.
    void queryClient.prefetchQuery({
      queryKey: detailKey,
      queryFn: () =>
        new Promise<SessionPayload>(resolve => {
          readDetail = () => resolve(createdSession);
        }),
    });
    const { result } = renderHook(() => useStopSession(), { wrapper: createWrapper(queryClient) });

    await act(async () => {
      await result.current.mutateAsync(createdSession);
    });
    await act(async () => reads[0]!([createdSession]));
    await act(async () => readDetail());
    expect(cachedRows(queryClient, listKey)[0]?.state).toBe("stopping");
    expect(queryClient.getQueryData<SessionPayload>(detailKey)?.state).toBe("stopping");
    await waitFor(() => expect(reads).toHaveLength(2));
    await act(async () => reads[1]!([{ ...createdSession, state: "stopped" }]));
    await waitFor(() => expect(cachedRows(queryClient, listKey)[0]?.state).toBe("stopped"));
  });

  // Invariant: a confirmed change shows in the cached lists before their slow reread ends.
  // Owner: the mutation of each change.
  describe("a list that takes long to read", () => {
    const listKey = sessionKeys.list({ workspace_id: WORKSPACE_ID });
    const parent: SessionPayload = { ...createdSession, id: "sess-parent", name: "Parent" };
    const child: SessionPayload = {
      ...createdSession,
      id: "sess-child",
      name: "Child",
      tree_parent_session_id: parent.id,
    };
    /** The list has its rows. Each later read stays open. */
    const slowList = (rows: SessionPayload[]) => {
      const queryClient = actionClient();
      queryClient.setQueryData(listKey, sessionListCache(rows));
      const observer = new QueryObserver(queryClient, {
        queryKey: listKey,
        queryFn: () => new Promise<InfiniteData<SessionsResponse, unknown>>(() => undefined),
      });
      onTestFinished(observer.subscribe(() => undefined));
      return queryClient;
    };
    const rowOf = (queryClient: QueryClient, id: string) =>
      cachedRows(queryClient, listKey).find(row => row.id === id);

    it("Should show the new name", async () => {
      vi.mocked(renameSession).mockResolvedValue({ ...child, name: "Release review" });
      const queryClient = slowList([parent, child]);
      const { result } = renderHook(() => useRenameSession(), {
        wrapper: createWrapper(queryClient),
      });
      await act(async () => {
        await result.current.mutateAsync({ ...child, name: "Release review" });
      });
      expect(rowOf(queryClient, child.id)?.name).toBe("Release review");
      expect(rowOf(queryClient, parent.id)?.name).toBe("Parent");
    });

    it("Should show the stop of the children only when the stop included them", async () => {
      vi.mocked(stopSession).mockResolvedValue({
        session_id: parent.id,
        status: "stopped",
        state: "stopped",
        verified: true,
        escalated: false,
      });
      const queryClient = slowList([parent, child]);
      const { result } = renderHook(() => useStopSession(), {
        wrapper: createWrapper(queryClient),
      });
      await act(async () => {
        await result.current.mutateAsync(parent);
      });
      expect(rowOf(queryClient, parent.id)?.state).toBe("stopped");
      expect(rowOf(queryClient, child.id)?.state).toBe("active");
      await act(async () => {
        await result.current.mutateAsync({ ...parent, includeChildren: true });
      });
      // The answer covers only the root. The daemon stops the children after it.
      expect(rowOf(queryClient, parent.id)?.state).toBe("stopped");
      expect(rowOf(queryClient, child.id)?.state).toBe("stopping");
    });

    it("Should show an archived subagent in each read and leave other projects alone", async () => {
      const queryClient = slowList([parent, child]);
      const searchKey = sessionKeys.list({
        workspace_id: WORKSPACE_ID,
        q: "Child",
        archive: "include",
      });
      queryClient.setQueryData(searchKey, sessionListCache([child]));
      // The daemon's rows have no `id`, and the page keeps their form.
      const pageKey = sessionKeys.subagents(WORKSPACE_ID, parent.id);
      const stored = { subagent_id: "sub-1", child_session_id: child.id, archived_at: null };
      // The branch of the parent leaves the archived rows out.
      const branchKey = sessionKeys.subagentBranch(WORKSPACE_ID, parent.id);
      for (const key of [pageKey, branchKey]) {
        queryClient.setQueryData(key, { pages: [{ subagents: [stored] }], pageParams: [""] });
      }
      const otherKey = sessionKeys.list({ workspace_id: "ws_beta" });
      queryClient.setQueryData(otherKey, sessionListCache([otherWorkspaceSession]));
      void queryClient.prefetchQuery({
        queryKey: otherKey,
        queryFn: () => new Promise<InfiniteData<SessionsResponse, unknown>>(() => undefined),
      });
      const subagent = { id: "sub-1", child_session_id: child.id } as SubagentView;
      const scope = { workspaceId: WORKSPACE_ID, sessionId: parent.id, profile: "default" };

      act(() =>
        refreshSubagentParents(queryClient, [{ key: "sub-1", subagent, scope }], { archivedAt })
      );
      await waitFor(() => expect(cachedIds(queryClient, listKey)).toEqual([parent.id]));
      expect(cachedRows(queryClient, searchKey)).toEqual([{ ...child, archived_at: archivedAt }]);
      expect(queryClient.getQueryData(pageKey)).toEqual({
        pages: [{ subagents: [{ ...stored, archived_at: archivedAt }] }],
        pageParams: [""],
      });
      expect(queryClient.getQueryData(branchKey)).toMatchObject({ pages: [{ subagents: [] }] });
      expect(queryClient.getQueryState(otherKey)?.fetchStatus).toBe("fetching");
    });

    it("Should show a move under a parent and accept the next move", async () => {
      vi.mocked(setSessionParent).mockResolvedValue(child);
      const queryClient = slowList([parent, { ...child, tree_parent_session_id: undefined }]);
      const { result } = renderHook(() => useSessionReparent(), {
        wrapper: createWrapper(queryClient),
      });
      act(() => result.current.adopt(child, parent));
      await waitFor(() =>
        expect(rowOf(queryClient, child.id)?.tree_parent_session_id).toBe(parent.id)
      );
      await waitFor(() => expect(result.current.pending).toBe(false));
    });
  });

  // Invariant: a confirmed mark leaves nothing to mark in any cached read, before a slow reread
  // ends. Owner: the mark-seen mutations.
  describe("mark seen", () => {
    const waiting: SessionPayload = {
      ...createdSession,
      badge: "needs-attention",
      board_column: "needs_you",
      attention: "turn_failed",
      attention_dismissible: true,
    };
    const parent: SessionPayload = {
      ...createdSession,
      id: "sess-parent",
      children: { total: 2, needs_you: 2, working: 0, waiting: 0, in_review: 0, done: 0 },
    };
    const childOf = (id: string): SessionPayload => ({
      ...waiting,
      id,
      tree_parent_session_id: parent.id,
    });
    const listKey = sessionKeys.list({ workspace_id: WORKSPACE_ID });
    const needsYouKey = sessionKeys.list({
      workspace_id: WORKSPACE_ID,
      board_column: ["needs_you"],
    });
    const seenClient = (rows: SessionPayload[]) => {
      const queryClient = actionClient();
      queryClient.setQueryData(listKey, sessionListCache(rows));
      queryClient.setQueryData(
        needsYouKey,
        sessionListCache(rows.filter(row => row.board_column === "needs_you"))
      );
      const { result } = renderHook(() => useMarkSessionSeenAction(), {
        wrapper: createWrapper(queryClient),
      });
      return { queryClient, result };
    };
    const rowOf = (queryClient: QueryClient, id: string) =>
      cachedRows(queryClient, listKey).find(row => row.id === id);

    it("Should clear one session, its Needs you row and the count of its parent", async () => {
      const first = childOf("sess-first");
      const second = childOf("sess-second");
      vi.mocked(markSessionSeen).mockResolvedValue({
        ...first,
        badge: "idle",
        board_column: "done",
        attention: undefined,
        attention_dismissible: false,
      });
      const { queryClient, result } = seenClient([parent, first, second]);
      const detailKey = sessionKeys.detail(WORKSPACE_ID, first.id);
      queryClient.setQueryData(detailKey, first);

      act(() => result.current.onMarkSeen(first));
      await waitFor(() =>
        expect(rowOf(queryClient, first.id)).toMatchObject({
          badge: "idle",
          board_column: "done",
          attention_dismissible: false,
        })
      );
      expect(queryClient.getQueryData(detailKey)).toMatchObject({ attention_dismissible: false });
      expect(cachedIds(queryClient, needsYouKey)).toEqual([second.id]);
      expect(rowOf(queryClient, parent.id)?.children).toMatchObject({ needs_you: 1, done: 1 });
      expect(queryClient.getQueryState(listKey)?.isInvalidated).toBe(true);
    });

    it("Should move a seen card to its new board column with the column counts", async () => {
      vi.mocked(markSessionSeen).mockResolvedValue({
        ...waiting,
        badge: "idle",
        board_column: "done",
        attention: undefined,
        attention_dismissible: false,
      });
      const { queryClient, result } = seenClient([waiting]);
      const doneKey = sessionKeys.list({ workspace_id: WORKSPACE_ID, board_column: ["done"] });
      const otherBoardKey = sessionKeys.list({
        workspace_id: WORKSPACE_ID,
        board_column: ["done"],
        agents: ["reviewer"],
      });
      for (const key of [doneKey, otherBoardKey]) {
        queryClient.setQueryData(key, sessionListCache([existingSession]));
      }
      const countsKey = sessionFacetsOptions({ workspace_id: WORKSPACE_ID }).queryKey;
      queryClient.setQueryData(countsKey, {
        by_profile: [],
        by_workspace: [],
        facets: {
          all: 2,
          board: { needs_you: 1, working: 0, waiting: 0, in_review: 0, done: 1 },
          finished: 0,
          idle: 1,
          instances_needing_attention: 0,
          needs_you: 1,
          terminal_approvals: 0,
          working: 0,
        },
      });

      // A board can read each page on its own. The card goes from any page to the first one.
      const pageOf = (board_column: SessionPayload["board_column"], cursor?: string) => {
        const { queryKey } = sessionCatalogPageQueryOptions(
          {
            workspace_id: WORKSPACE_ID,
            board_column: [board_column],
            skip_total: cursor !== undefined,
          },
          cursor
        );
        const sessions = board_column === "needs_you" ? [waiting] : [existingSession];
        queryClient.setQueryData(queryKey, sessionListCache(sessions).pages[0]!);
        return () => queryClient.getQueryData(queryKey)?.sessions.map(({ id }) => id);
      };
      const needsYouPage = pageOf("needs_you", "page-2");
      const donePage = pageOf("done");
      const laterDonePage = pageOf("done", "page-2");

      act(() => result.current.onMarkSeen(waiting));
      await waitFor(() => expect(cachedIds(queryClient, needsYouKey)).toEqual([]));
      expect(needsYouPage()).toEqual([]);
      expect(donePage()).toEqual([waiting.id, existingSession.id]);
      expect(laterDonePage()).toEqual([existingSession.id]);
      expect(cachedIds(queryClient, doneKey)).toEqual([waiting.id, existingSession.id]);
      expect(cachedIds(queryClient, otherBoardKey)).toEqual([existingSession.id]);
      expect(queryClient.getQueryData(countsKey)?.facets.board).toMatchObject({
        needs_you: 0,
        done: 2,
      });
    });

    it.each([
      { origin: "delegated", failures: 1, attention: 0, urgent: "running" },
      { origin: "provider_native", failures: 1, attention: 0, urgent: "failed" },
      // The reads miss one subagent, and the mark explains only one of the two failures.
      { origin: "delegated", failures: 2, attention: 0, urgent: "failed" },
      // The provider's own subagent waits, and no mark clears it.
      { origin: "delegated", failures: 1, attention: 1, urgent: "attention" },
    ])(
      "Should show $urgent on the parent after the mark of a failed $origin subagent of $failures failures and $attention requests",
      async ({ origin, failures, attention, urgent }) => {
        const summary = { total: 3, live: 1, failed: failures, attention, unseen: 1 };
        const delegating = {
          ...parent,
          subagent_summary: { ...summary, most_urgent: "failed" },
        };
        vi.mocked(markSessionsSeen).mockResolvedValue({
          dry_run: false,
          matched: 1,
          marked: 1,
          acknowledged: 0,
          unchanged: 0,
          skipped: 0,
          skip_counts: {},
          failures: [],
        });
        const { queryClient, result } = seenClient([delegating]);
        const failed = {
          subagent_id: "sub-1",
          parent_session_id: parent.id,
          origin,
          status: "failed",
        };
        queryClient.setQueryData(sessionKeys.subagents(WORKSPACE_ID, parent.id), {
          pages: [{ subagents: [failed] }],
          pageParams: [""],
        });

        act(() => result.current.onMarkFamilySeen(delegating));
        await waitFor(() =>
          expect(rowOf(queryClient, parent.id)?.subagent_summary).toMatchObject({
            unseen: 0,
            most_urgent: urgent,
          })
        );
      }
    );

    it.each([
      { answer: "seen", dismissible: false, unseen: 0 },
      { answer: "a new failure", dismissible: true, unseen: 1 },
    ])(
      "Should leave $unseen unseen on the parent when the answer for a subagent is $answer",
      async ({ dismissible, unseen }) => {
        // No subagent read is cached, so the parent takes the change from the catalog row.
        const delegated: SessionPayload = {
          ...childOf("sess-delegated"),
          lineage: {
            kind: "spawn",
            spawn_role: "subagent",
            parent_session_id: parent.id,
            root_session_id: parent.id,
            spawn_depth: 1,
            auto_stop_on_parent: false,
            notify_creator: false,
            spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
            permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
          },
        };
        const delegating: SessionPayload = {
          ...parent,
          subagent_summary: {
            total: 1,
            live: 0,
            failed: 1,
            attention: 0,
            unseen: 1,
            most_urgent: "failed",
          },
        };
        vi.mocked(markSessionSeen).mockResolvedValue({
          ...delegated,
          attention_dismissible: dismissible,
        });
        const { queryClient, result } = seenClient([delegating, delegated]);

        act(() => result.current.onMarkSeen(delegated));
        await waitFor(() => expect(queryClient.getQueryState(listKey)?.isInvalidated).toBe(true));
        expect(rowOf(queryClient, parent.id)?.subagent_summary).toMatchObject({
          unseen,
          most_urgent: unseen ? "failed" : "",
        });
      }
    );

    it("Should show the answer for each subagent of a batch", async () => {
      const settled = childOf("sess-settled");
      const resumed: SessionPayload = { ...childOf("sess-resumed"), state: "stopped" };
      // Another computer has a session with the same ID, which still needs the user.
      const computerId = "cmp_devbox";
      const remoteKey = sessionKeys.forComputer(computerId).list({ workspace_id: WORKSPACE_ID });
      const seen = { attention: undefined, attention_dismissible: false };
      vi.mocked(markSessionSeen).mockImplementation(
        async (_ws, id, _profile, _signal, computer) => {
          if (computer) return settled;
          return id === resumed.id
            ? { ...resumed, ...seen, state: "active", badge: "running", board_column: "working" }
            : { ...settled, ...seen, badge: "idle", board_column: "done" };
        }
      );
      const { queryClient } = seenClient([parent, settled, resumed]);
      queryClient.setQueryData(remoteKey, sessionListCache([settled]));
      const { result } = renderHook(() => useSessionSubagentActions(), {
        wrapper: createWrapper(queryClient),
      });
      const scope = { workspaceId: WORKSPACE_ID, sessionId: parent.id, profile: "default" };
      const entryOf = (id: string, key: string, computer?: string) => ({
        key,
        subagent: {
          id: `sub-${id}`,
          title: id,
          origin: "delegated",
          status: "failed",
          child_session_id: id,
          attention_dismissible: true,
        } as SubagentView,
        scope: { ...scope, computerId: computer },
      });
      const entries = [
        entryOf(settled.id, "settled"),
        entryOf(resumed.id, "resumed"),
        entryOf(settled.id, "remote", computerId),
      ];

      act(() => result.current.actOnMany("mark-seen", entries));
      await waitFor(() =>
        expect(rowOf(queryClient, resumed.id)).toMatchObject({
          state: "active",
          badge: "running",
          board_column: "working",
        })
      );
      expect(rowOf(queryClient, settled.id)).toMatchObject({ badge: "idle", board_column: "done" });
      expect(cachedRows(queryClient, remoteKey)).toMatchObject([
        { attention_dismissible: true, board_column: "needs_you" },
      ]);
      expect(rowOf(queryClient, parent.id)?.children).toMatchObject({
        needs_you: 0,
        working: 1,
        done: 1,
      });
    });

    it("UT-019: Should rest an interrupted session as Idle and leave a released one alone", async () => {
      const closed = { state: "stopped", stop_reason: "shutdown" } as const;
      const interrupted: SessionPayload = {
        ...childOf("sess-interrupted"),
        ...closed,
        attention: undefined,
        restart: { state: "interrupted", can_continue: true, reason: "disabled" },
      };
      const released: SessionPayload = {
        ...createdSession,
        ...closed,
        id: "sess-released",
        badge: "idle",
        tree_parent_session_id: parent.id,
        restart: { state: "idle", can_continue: false },
      };
      vi.mocked(markSessionsSeen).mockResolvedValue({
        dry_run: false,
        matched: 2,
        marked: 1,
        acknowledged: 0,
        unchanged: 1,
        skipped: 0,
        skip_counts: {},
        failures: [],
      });
      const { queryClient, result } = seenClient([parent, interrupted, released]);

      act(() => result.current.onMarkFamilySeen(parent));
      await waitFor(() =>
        expect(rowOf(queryClient, interrupted.id)).toMatchObject({
          badge: "idle",
          restart: { state: "interrupted" },
        })
      );
      expect(rowOf(queryClient, released.id)).toEqual(released);
    });

    it("Should clear a whole family and keep an open request as work", async () => {
      const failed = childOf("sess-failed");
      const asking: SessionPayload = {
        ...childOf("sess-asking"),
        badge: "waiting-for-input",
        attention: undefined,
        attention_dismissible: false,
        attention_acknowledgeable: true,
      };
      vi.mocked(markSessionsSeen).mockResolvedValue({
        dry_run: false,
        matched: 3,
        marked: 2,
        acknowledged: 1,
        unchanged: 1,
        skipped: 0,
        skip_counts: {},
        failures: [],
      });
      const { queryClient, result } = seenClient([parent, failed, asking, waiting]);

      act(() => result.current.onMarkFamilySeen(parent));
      await waitFor(() =>
        expect(rowOf(queryClient, parent.id)?.children).toMatchObject({
          needs_you: 0,
          working: 1,
          done: 1,
        })
      );
      expect(rowOf(queryClient, failed.id)).toMatchObject({
        badge: "idle",
        attention_dismissible: false,
      });
      expect(rowOf(queryClient, asking.id)).toMatchObject({
        badge: "running",
        attention_acknowledgeable: false,
        attention_acknowledged: true,
      });
      // The session outside the family still waits.
      expect(cachedIds(queryClient, needsYouKey)).toEqual([waiting.id]);
    });

    it.each([
      { state: "active", check: "", place: { badge: "waiting", board_column: "waiting" } },
      { state: "active", check: "running", place: { badge: "running", board_column: "working" } },
      { state: "paused", check: "", place: { badge: "idle", board_column: "done" } },
    ])(
      "Should show $place.board_column for an $state always-on agent with the check '$check' after a family mark",
      async ({ state, check, place }) => {
        const main: SessionPayload = {
          ...waiting,
          state: "stopped",
          instance_summary: {
            state,
            // The proposals stay open, but the mark of the main session clears their alert.
            pending_proposals_count: 2,
            pending_skill_reviews_count: 1,
            unread_failures_count: 1,
            checks_enabled: true,
            active_schedules_count: 0,
            last_check_status: check,
          } as SessionPayload["instance_summary"],
        };
        vi.mocked(markSessionsSeen).mockResolvedValue({
          dry_run: false,
          matched: 1,
          marked: 1,
          acknowledged: 0,
          unchanged: 0,
          skipped: 0,
          skip_counts: {},
          failures: [],
        });
        const { queryClient, result } = seenClient([main]);

        act(() => result.current.onMarkFamilySeen(main));
        await waitFor(() =>
          expect(rowOf(queryClient, main.id)).toMatchObject({
            ...place,
            attention_dismissible: false,
            instance_summary: { unread_failures_count: 0, pending_proposals_count: 2 },
          })
        );
      }
    );

    it("Should keep the sessions that the daemon refused", async () => {
      const changed = childOf("sess-changed");
      const seen = childOf("sess-seen");
      vi.mocked(markSessionsSeen).mockResolvedValue({
        dry_run: false,
        matched: 3,
        marked: 1,
        acknowledged: 0,
        unchanged: 1,
        skipped: 1,
        skip_counts: { attention_changed: 1 },
        failures: [
          {
            session_id: changed.id,
            code: "attention_changed",
            error: "The session could not be marked as seen.",
          },
        ],
      });
      const { queryClient, result } = seenClient([parent, changed, seen]);

      act(() => result.current.onMarkFamilySeen(parent));
      await waitFor(() => expect(cachedIds(queryClient, needsYouKey)).toEqual([changed.id]));
      expect(rowOf(queryClient, parent.id)?.children?.needs_you).toBe(1);
    });
  });

  // Invariant: an unreadable detail cannot authorize deletion from a stale catalog row.
  // Owning layer: lifecycle actions; canonical suite: this shared action-hook suite.
  it("Should keep deletion blocked when the current detail cannot be read", async () => {
    vi.mocked(fetchSessionById).mockRejectedValue(new Error("Detail unavailable"));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result, unmount } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(client),
    });
    act(() => result.current.actions.onDelete(createdSession));
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
    act(() => result.current.deleteDialog.onConfirm());
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith("Detail unavailable"));
    expect(deleteSession).not.toHaveBeenCalled();
    expect(result.current.deleteDialog.open).toBe(true);
    unmount();
    client.clear();
  });

  // Invariant: dismissal cancels the current read, duplicate confirms share one read, and a
  // replacement target can still confirm.
  // Owning layer/canonical suite: lifecycle actions; only detail adapter I/O is deferred.
  it.each([false, true])(
    "Should cancel a pre-read, deduplicate confirmation, and handle replacement=%s",
    async replace => {
      vi.mocked(deleteSession).mockResolvedValue(undefined);
      let resolveConfirm!: (session: SessionPayload) => void;
      const confirmationRead = new Promise<SessionPayload>(resolve => {
        resolveConfirm = resolve;
      });
      vi.mocked(fetchSessionById)
        .mockResolvedValueOnce(createdSession)
        .mockReturnValueOnce(confirmationRead);
      if (replace)
        vi.mocked(fetchSessionById).mockResolvedValueOnce({
          ...createdSession,
          id: "replacement",
        });
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const { result, unmount } = renderHook(() => useSessionLifecycleActions(), {
        wrapper: createWrapper(client),
      });
      act(() => result.current.actions.onDelete(createdSession));
      await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
      act(() => {
        result.current.deleteDialog.onConfirm();
        result.current.deleteDialog.onConfirm();
      });
      await waitFor(() => expect(fetchSessionById).toHaveBeenCalledTimes(2));
      // A second click while the detail reread is pending must not schedule another reread.
      expect(fetchSessionById).toHaveBeenCalledTimes(2);
      act(() => result.current.deleteDialog.onOpenChange(false));
      await waitFor(() => expect(result.current.deleteDialog.open).toBe(false));
      if (replace)
        act(() => result.current.actions.onDelete({ ...createdSession, id: "replacement" }));
      if (replace) {
        await waitFor(() => expect(fetchSessionById).toHaveBeenCalledTimes(3));
        await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
      }
      await act(async () => {
        resolveConfirm(createdSession);
        await confirmationRead;
      });
      expect(deleteSession).not.toHaveBeenCalled();
      await waitFor(() => expect(fetchSessionById).toHaveBeenCalledTimes(replace ? 3 : 2));
      expect(result.current.deleteDialog.open).toBe(replace);
      if (replace) expect(result.current.deleteDialog.session?.id).toBe("replacement");
      if (replace) {
        act(() => result.current.deleteDialog.onConfirm());
        await waitFor(() => expect(deleteSession).toHaveBeenCalledOnce());
        expect(vi.mocked(deleteSession).mock.calls[0]?.[1]).toBe("replacement");
      }
      unmount();
      client.clear();
    }
  );

  it("keeps the delete confirmation open until deletion succeeds", async () => {
    let resolveDelete!: () => void;
    vi.mocked(deleteSession).mockImplementation(
      () =>
        new Promise<void>(resolve => {
          resolveDelete = resolve;
        })
    );
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const { result } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => {
      result.current.actions.onDelete(createdSession);
    });
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));

    act(() => result.current.deleteDialog.onConfirm());

    await waitFor(() => expect(result.current.deleteDialog.isDeleting).toBe(true));
    expect(result.current.deleteDialog.open).toBe(true);
    expect(result.current.deleteDialog.session).toEqual(createdSession);

    act(() => result.current.deleteDialog.onOpenChange(false));
    expect(result.current.deleteDialog.open).toBe(true);

    await act(async () => resolveDelete());
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(false));
    expect(result.current.deleteDialog.session?.id).toBe(createdSession.id);
  });

  it("keeps the rename dialog open until the durable rename succeeds", async () => {
    let resolveRename!: (session: SessionPayload) => void;
    vi.mocked(renameSession).mockImplementation(
      () =>
        new Promise<SessionPayload>(resolve => {
          resolveRename = resolve;
        })
    );
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const { result } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => result.current.actions.onRename(createdSession));
    expect(result.current.renameDialog.open).toBe(true);

    act(() => result.current.renameDialog.onConfirm("Release review"));
    await waitFor(() => expect(result.current.renameDialog.isRenaming).toBe(true));
    expect(renameSession).toHaveBeenCalledWith(
      WORKSPACE_ID,
      createdSession.id,
      createdSession.profile_name,
      { name: "Release review" }
    );

    act(() => result.current.renameDialog.onOpenChange(false));
    expect(result.current.renameDialog.open).toBe(true);

    await act(async () => resolveRename({ ...createdSession, name: "Release review" }));
    await waitFor(() => expect(result.current.renameDialog.open).toBe(false));
    expect(result.current.renameDialog.session).toBeNull();
  });

  // Invariant: a drop adopts the row's session under its new parent through the
  // session's own profile, and the confirmation's Undo makes it top-level again.
  it("adopts a session under a parent and undoes it from the toast", async () => {
    const parent = { ...createdSession, id: "sess-parent", name: "Parent" };
    const owned = { ...createdSession, profile_name: "work" };
    vi.mocked(setSessionParent).mockResolvedValue(owned);
    vi.mocked(clearSessionParent).mockResolvedValue(owned);
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries").mockResolvedValue(undefined);
    const { result } = renderHook(() => useSessionLifecycleActions(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => result.current.actions.onAdopt?.(owned, parent));
    await waitFor(() =>
      expect(setSessionParent).toHaveBeenCalledWith(WORKSPACE_ID, owned.id, "work", "sess-parent")
    );
    await waitFor(() => expect(toast.success).toHaveBeenCalled());
    expect(invalidateSpy).toHaveBeenCalledWith(
      {
        queryKey: sessionKeys.workspaceLists(WORKSPACE_ID),
      },
      { cancelRefetch: false }
    );
    const options = vi.mocked(toast.success).mock.calls.at(-1)?.[1] as {
      action: { label: string; onClick: () => void };
    };
    expect(options.action.label).toBe("Undo");
    act(() => options.action.onClick());
    await waitFor(() =>
      expect(clearSessionParent).toHaveBeenCalledWith(WORKSPACE_ID, owned.id, "work")
    );
  });

  it("updates the detail cache and invalidates session views after rename", async () => {
    const renamed = { ...createdSession, name: "Release review" };
    vi.mocked(renameSession).mockResolvedValue(renamed);
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const catalogKey = sessionKeys.workspaceLists(WORKSPACE_ID);
    queryClient.setQueryData(catalogKey, { sessions: [createdSession] });
    const { result } = renderHook(() => useRenameSession(), {
      wrapper: createWrapper(queryClient),
    });

    await act(async () => {
      await result.current.mutateAsync({ ...createdSession, name: "Release review" });
    });

    expect(queryClient.getQueryData(sessionKeys.detail(WORKSPACE_ID, createdSession.id))).toEqual(
      renamed
    );
    expect(
      queryClient.getQueryState(sessionKeys.detail(WORKSPACE_ID, createdSession.id))?.isInvalidated
    ).toBe(true);
    expect(queryClient.getQueryState(catalogKey)?.isInvalidated).toBe(true);
  });

  it.each(["started", "error"] as const)(
    "publishes scoped Goal feedback for a busy %s result while retaining rejection semantics",
    async outcome => {
      const goal: SessionGoalCommandResult = {
        outcome,
        reason_code: outcome === "error" ? "goal_replace_required" : null,
        replaced_run_id: null,
        snapshot: {
          run_id: "run-current",
          node_id: "goal",
          objective: "Keep current work",
          origin_session_id: createdSession.id,
          bound_session_id: createdSession.id,
          status: "active",
          run_status: "running",
          turns_used: 1,
          turn_limit: 20,
          live: true,
          cause: null,
          contract_summary: "Complete the objective",
          last_verdict: null,
          context: {
            state: "unknown",
            used: null,
            size: null,
            ratio: null,
            nudge_ratio: 0.8,
            reported_at: null,
          },
        },
      };
      const failure = new SessionGoalCommandError(goal, 409, createdSession.id);
      if (outcome === "error") vi.mocked(sendSessionPrompt).mockRejectedValue(failure);
      else vi.mocked(sendSessionPrompt).mockResolvedValue(goal);
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      const foreignGoal = { goal: { ...goal.snapshot, run_id: "foreign-run" } };
      queryClient.setQueryData(sessionKeys.goal("ws_beta", createdSession.id), foreignGoal);
      const { result } = renderHook(() => useSendSessionPrompt(), {
        wrapper: createWrapper(queryClient),
      });
      const message = "/goal New objective";

      await act(async () => {
        const pending = result.current.mutateAsync({
          id: createdSession.id,
          message,
          mode: "steer",
        });
        if (outcome === "error") await expect(pending).rejects.toBe(failure);
        else await expect(pending).resolves.toBe(goal);
      });

      expect(sessionStore.getSnapshot().context.goalFeedback[createdSession.id]).toMatchObject({
        command: message,
        result: goal,
        errorVisible: outcome === "error",
      });
      expect(queryClient.getQueryData(sessionKeys.goal(WORKSPACE_ID, createdSession.id))).toEqual({
        goal: goal.snapshot,
      });
      expect(queryClient.getQueryData(sessionKeys.goal("ws_beta", createdSession.id))).toEqual(
        foreignGoal
      );
    }
  );

  it("keeps refused browser feedback and removes it only after steer acceptance", async () => {
    const scope = { workspaceId: WORKSPACE_ID };
    const id = createdSession.id;
    const annotation = {
      id: "note",
      kind: "browser-annotation",
      tab_id: "brw_preview",
      page_title: "Preview",
      page_url: "http://localhost:5173",
      comment: "Fix the total",
      target_summary: "Total",
    };
    const store = pendingBrowserAnnotationsStore;
    store.add({ ...scope, targetSessionId: id, annotation });
    try {
      vi.mocked(sendSessionPrompt).mockRejectedValueOnce(new Error("Busy")).mockResolvedValueOnce({
        delivery: "injected",
        disposition: "steering",
        idempotency_key: "key",
        message_id: "message",
        queue_position: 0,
        replayed: false,
        status: "steering",
      });
      const { result } = renderHook(() => useSendSessionPrompt(), {
        wrapper: createWrapper(new QueryClient()),
      });
      const request = {
        id,
        message: "Review",
        mode: "steer" as const,
        browserAnnotations: [annotation],
      };
      await act(async () => {
        await expect(result.current.mutateAsync(request)).rejects.toThrow("Busy");
      });
      expect(store.get(id, scope)).toHaveLength(1);
      await act(async () => {
        await result.current.mutateAsync(request);
      });
      expect(sendSessionPrompt).toHaveBeenLastCalledWith(
        WORKSPACE_ID,
        id,
        expect.objectContaining({ mode: "steer", browser_annotations: [annotation] })
      );
      expect(store.get(id, scope)).toHaveLength(0);
    } finally {
      store.clear(id, scope);
    }
  });

  it("useSendSessionPrompt builds the canonical durable request with the resolved busy verb", async () => {
    vi.mocked(sendSessionPrompt).mockResolvedValue({
      delivery: "after_turn",
      disposition: "queued",
      entry_id: "inp_4d8",
      idempotency_key: "idempotency-001",
      message_id: "message-001",
      queue_position: 1,
      replayed: false,
      status: "queued",
    });
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const { result } = renderHook(() => useSendSessionPrompt(), {
      wrapper: createWrapper(queryClient),
    });

    await act(async () => {
      await result.current.mutateAsync({
        id: createdSession.id,
        idempotencyKey: "idempotency-001",
        message: "Queue this durable input.",
        messageId: "message-001",
        mode: "queue",
      });
    });

    expect(sendSessionPrompt).toHaveBeenCalledWith(WORKSPACE_ID, createdSession.id, {
      idempotency_key: "idempotency-001",
      message_id: "message-001",
      messages: [
        {
          id: "message-001",
          parts: [{ text: "Queue this durable input.", type: "text" }],
          role: "user",
        },
      ],
      mode: "queue",
    });
  });

  it.each([
    ["only a message id", { messageId: "message-001" }],
    ["only an idempotency key", { idempotencyKey: "idempotency-001" }],
    ["a blank message id", { idempotencyKey: "idempotency-001", messageId: "   " }],
    ["a blank idempotency key", { idempotencyKey: "   ", messageId: "message-001" }],
  ])("useSendSessionPrompt rejects %s in an explicit action identity", async (_case, identity) => {
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const { result } = renderHook(() => useSendSessionPrompt(), {
      wrapper: createWrapper(queryClient),
    });

    await act(async () => {
      await expect(
        result.current.mutateAsync({
          id: createdSession.id,
          message: "Queue this durable input.",
          mode: "queue",
          ...identity,
        })
      ).rejects.toThrow(
        "A session prompt action requires both non-empty message_id and idempotency_key"
      );
    });

    expect(sendSessionPrompt).not.toHaveBeenCalled();
  });

  it.each(["steer", "interrupt"] as const)(
    "useSendSessionPrompt sends %s with a strict fence when the active turn is known and without one otherwise",
    async mode => {
      vi.mocked(sendSessionPrompt).mockResolvedValue({
        delivery: "direct",
        disposition: mode === "steer" ? "steering" : "interrupting",
        idempotency_key: "idempotency-001",
        message_id: "message-001",
        queue_position: 0,
        replayed: false,
        status: mode === "steer" ? "steering" : "interrupting",
        turn_id: "turn-001",
      });
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      const { result } = renderHook(() => useSendSessionPrompt(), {
        wrapper: createWrapper(queryClient),
      });

      await act(async () => {
        await result.current.mutateAsync({
          expectedTurnId: "turn-001",
          id: createdSession.id,
          idempotencyKey: "idempotency-001",
          message: "Replace the active work.",
          messageId: "message-001",
          mode,
        });
        await result.current.mutateAsync({
          id: createdSession.id,
          idempotencyKey: "idempotency-002",
          message: "Let the daemon pick the turn.",
          messageId: "message-002",
          mode,
        });
      });

      expect(sendSessionPrompt).toHaveBeenNthCalledWith(
        1,
        WORKSPACE_ID,
        createdSession.id,
        expect.objectContaining({ expected_turn_id: "turn-001", mode })
      );
      expect(sendSessionPrompt).toHaveBeenNthCalledWith(
        2,
        WORKSPACE_ID,
        createdSession.id,
        expect.not.objectContaining({ expected_turn_id: expect.anything() })
      );
    }
  );

  it("useReplaceSessionInput swaps the original durable id only in the owning queue", async () => {
    const replacement: SessionInputPayload = {
      ...queuedInput,
      id: "input-replacement",
      text: "Replacement queued input",
    };
    vi.mocked(replaceSessionInput).mockResolvedValue(replacement);
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const owningQueue: SessionInputsResponse = {
      inputs: [queuedInput],
      queue: { cap: 10, entries: 1 },
    };
    const otherSessionQueue: SessionInputsResponse = {
      inputs: [{ ...queuedInput, id: "other-session-input", session_id: "sess-other" }],
    };
    const otherWorkspaceQueue: SessionInputsResponse = {
      inputs: [{ ...queuedInput, id: "other-workspace-input" }],
    };
    queryClient.setQueryData(sessionKeys.inputQueue(WORKSPACE_ID, createdSession.id), owningQueue);
    queryClient.setQueryData(sessionKeys.inputQueue(WORKSPACE_ID, "sess-other"), otherSessionQueue);
    queryClient.setQueryData(
      sessionKeys.inputQueue("ws_beta", createdSession.id),
      otherWorkspaceQueue
    );

    const { result } = renderHook(() => useReplaceSessionInput(WORKSPACE_ID, createdSession.id), {
      wrapper: createWrapper(queryClient),
    });
    await act(async () => {
      await result.current.mutateAsync({
        queueEntryId: queuedInput.id,
        request: {
          idempotency_key: "idem-edit",
          message_id: "message-edit",
          text: replacement.text,
        },
      });
    });

    expect(replaceSessionInput).toHaveBeenCalledWith(
      WORKSPACE_ID,
      createdSession.id,
      queuedInput.id,
      {
        idempotency_key: "idem-edit",
        message_id: "message-edit",
        text: replacement.text,
      },
      undefined,
      "local"
    );
    // The daemon's queue summary survives a list-only write; the reread refreshes it.
    expect(
      queryClient.getQueryData(sessionKeys.inputQueue(WORKSPACE_ID, createdSession.id))
    ).toEqual({ inputs: [replacement], queue: { cap: 10, entries: 1 } });
    expect(queryClient.getQueryData(sessionKeys.inputQueue(WORKSPACE_ID, "sess-other"))).toEqual(
      otherSessionQueue
    );
    expect(queryClient.getQueryData(sessionKeys.inputQueue("ws_beta", createdSession.id))).toEqual(
      otherWorkspaceQueue
    );
  });

  it("queue promote and cancel remove only the acknowledged durable entry", async () => {
    const promptResult = {
      delivery: "interrupt_then_prompt" as const,
      idempotency_key: "idem-mutation",
      message_id: "message-mutation",
      queue_position: 0,
      replayed: false,
      status: "steering",
    };
    vi.mocked(promoteSessionInputToSteer).mockResolvedValue(promptResult);
    vi.mocked(cancelQueuedSessionPrompt).mockResolvedValue({
      ...promptResult,
      delivery: "none",
      status: "canceled",
    });
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const retained = { ...queuedInput, id: "input-retained" };
    queryClient.setQueryData<SessionInputsResponse>(
      sessionKeys.inputQueue(WORKSPACE_ID, createdSession.id),
      { inputs: [queuedInput, retained], queue: { cap: 10, entries: 2 } }
    );

    const promote = renderHook(() => usePromoteSessionInput(WORKSPACE_ID, createdSession.id), {
      wrapper: createWrapper(queryClient),
    });
    await act(async () => {
      await promote.result.current.mutateAsync({
        queueEntryId: queuedInput.id,
        request: {
          expected_turn_id: "turn-active",
          idempotency_key: "idem-mutation",
          message_id: "message-mutation",
          text: queuedInput.text,
        },
      });
    });
    expect(
      queryClient.getQueryData(sessionKeys.inputQueue(WORKSPACE_ID, createdSession.id))
    ).toEqual({ inputs: [retained], queue: { cap: 10, entries: 2 } });

    const cancel = renderHook(() => useCancelSessionInput(WORKSPACE_ID, createdSession.id), {
      wrapper: createWrapper(queryClient),
    });
    await act(async () => {
      await cancel.result.current.mutateAsync(retained.id);
    });
    expect(
      queryClient.getQueryData(sessionKeys.inputQueue(WORKSPACE_ID, createdSession.id))
    ).toEqual({ inputs: [], queue: { cap: 10, entries: 2 } });
  });

  it("Should show a dispatch first observed by clear when the queue has not refreshed", async () => {
    const queryClient = new QueryClient();
    const key = sessionKeys.inputQueue(WORKSPACE_ID, createdSession.id);
    const queue = { cap: 10, entries: 1 };
    queryClient.setQueryData<SessionInputsResponse>(key, { inputs: [queuedInput], queue });
    const dispatching: SessionInputPayload = {
      ...queuedInput,
      id: "in-flight",
      mode: "steer",
      status: "dispatching",
      queue_generation: 2,
    };
    vi.mocked(clearSessionInputs).mockResolvedValueOnce({
      cleared_count: 1,
      inputs: [dispatching, { ...queuedInput, status: "canceled" }],
      queue_generation: 2,
    });
    const { result } = renderHook(() => useClearSessionInputs(WORKSPACE_ID, createdSession.id), {
      wrapper: createWrapper(queryClient),
    });
    await act(async () => {
      await result.current.mutateAsync([queuedInput.id]);
    });
    expect(queryClient.getQueryData(key)).toEqual({ inputs: [dispatching], queue });
  });

  it("Should not lose new arrivals or resurrect a finished dispatch on a late clear response", async () => {
    const queryClient = new QueryClient();
    const key = sessionKeys.inputQueue(WORKSPACE_ID, createdSession.id);
    const next = { ...queuedInput, id: "new", queue_generation: 2 };
    const latest = { inputs: [next], queue: { cap: 10, entries: 1 } };
    vi.mocked(clearSessionInputs).mockImplementationOnce(async () => {
      queryClient.setQueryData<SessionInputsResponse>(key, latest);
      return {
        cleared_count: 1,
        inputs: [
          { ...queuedInput, status: "canceled" },
          { ...queuedInput, id: "in-flight", status: "dispatching" },
        ],
        queue_generation: 2,
      };
    });
    const { result } = renderHook(() => useClearSessionInputs(WORKSPACE_ID, createdSession.id), {
      wrapper: createWrapper(queryClient),
    });
    await act(async () => {
      await result.current.mutateAsync([queuedInput.id]);
    });
    expect(queryClient.getQueryData(key)).toEqual(latest);
  });

  it("useClearSessionInputs keeps what the daemon did not cancel and its queue summary", async () => {
    const dispatching: SessionInputPayload = {
      ...queuedInput,
      id: "input-dispatching",
      status: "dispatching",
    };
    vi.mocked(clearSessionInputs).mockResolvedValue({
      cleared_count: 1,
      inputs: [{ ...queuedInput, status: "canceled" }, dispatching],
      queue_generation: 2,
    });
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    queryClient.setQueryData<SessionInputsResponse>(
      sessionKeys.inputQueue(WORKSPACE_ID, createdSession.id),
      { inputs: [queuedInput, dispatching], queue: { cap: 10, entries: 2 } }
    );

    const { result } = renderHook(() => useClearSessionInputs(WORKSPACE_ID, createdSession.id), {
      wrapper: createWrapper(queryClient),
    });
    await act(async () => {
      await result.current.mutateAsync([queuedInput.id]);
    });

    expect(clearSessionInputs).toHaveBeenCalledWith(
      WORKSPACE_ID,
      createdSession.id,
      [queuedInput.id],
      undefined,
      "local"
    );
    // A dispatching entry is never canceled implicitly: it stays visible until it leaves on its own.
    expect(
      queryClient.getQueryData(sessionKeys.inputQueue(WORKSPACE_ID, createdSession.id))
    ).toEqual({ inputs: [dispatching], queue: { cap: 10, entries: 2 } });
  });
});

// Batch invariant: the lifecycle owner serializes existing mutations, preserves per-id results,
// and retries only failures. Adapter I/O remains this suite's existing mock boundary.
describe("session lifecycle batches", () => {
  beforeEach(() => {
    vi.resetAllMocks();
    vi.mocked(listSessionDescendants).mockResolvedValue([]);
    vi.mocked(listSessionDescendants).mockResolvedValue([]);
    vi.mocked(fetchSessionById).mockImplementation(async id => ({ ...createdSession, id }));
  });
  function lifecycle(options: Parameters<typeof useSessionLifecycleActions>[0] = {}) {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    return renderHook(() => useSessionLifecycleActions(options), {
      wrapper: createWrapper(client),
    });
  }

  // Invariant: selection parity verbs apply only to eligible rows, keep owner routing and
  // publish per-item progress and report each failure after all outstanding targets settle.
  // Owner/canonical suite: lifecycle batch hook, mocked only at adapter I/O.
  it.each(["mark-seen", "make-top-level"] as const)(
    "Should apply %s with per-item outcomes",
    async action => {
      const eligible = Array.from({ length: 5 }, (_, index) => ({
        ...createdSession,
        id: `eligible-${index}`,
        name: `Eligible ${index}`,
        attention_dismissible: true,
        lineage: {
          ...createdSession.lineage,
          kind: "provenance",
          parent_session_id: `parent-${index}`,
          root_session_id: `parent-${index}`,
        },
      })) as SessionPayload[];
      let release!: () => void;
      const held = new Promise<void>(resolve => {
        release = resolve;
      });
      let active = 0;
      let peak = 0;
      const execute = async (_workspace: string, id: string) => {
        active++;
        peak = Math.max(peak, active);
        if (id === eligible[0]!.id) await held;
        active--;
        if (id === eligible[1]!.id) throw new Error("Denied for this session");
        return { ...createdSession, id };
      };
      if (action === "mark-seen") vi.mocked(markSessionSeen).mockImplementation(execute);
      else vi.mocked(clearSessionParent).mockImplementation(execute);
      const { result } = lifecycle();
      const selected = [
        ...eligible,
        { ...createdSession, attention_dismissible: false, lineage: undefined },
      ];
      act(() => {
        if (action === "mark-seen") result.current.actions.onMarkSeenMany?.(selected);
        else result.current.actions.onMakeTopLevelMany?.(selected);
      });
      const mutation = action === "mark-seen" ? markSessionSeen : clearSessionParent;
      await waitFor(() => expect(mutation).toHaveBeenCalledTimes(5));
      await waitFor(() =>
        expect(result.current.batchResults.map(row => row.status)).toEqual([
          "running",
          "failed",
          "done",
          "done",
          "done",
        ])
      );
      expect(result.current.actions.pendingAction).toBe(action);
      expect(result.current.actions.pendingSessionIds).toEqual([eligible[0]!.id]);
      act(() => result.current.actions.onMoveToLater?.(createdSession));
      expect(result.current.laterDialog.open).toBe(false);
      act(() => result.current.actions.onBackFromLater?.(createdSession));
      expect(resumeSessionFromLater).not.toHaveBeenCalled();
      expect(toast.error).not.toHaveBeenCalled();
      await act(async () => release());
      await waitFor(() => expect(result.current.actions.pendingAction).toBeNull());
      expect(peak).toBeLessThanOrEqual(3);
      expect(peak).toBeGreaterThan(1);
      expect(toast.error).toHaveBeenCalledWith(expect.stringContaining("4 sessions"), {
        description: expect.stringContaining("Eligible 1: Denied for this session"),
      });
      expect(
        vi
          .mocked(mutation)
          .mock.calls.every(call => call[0] === WORKSPACE_ID && call[2] === "default")
      ).toBe(true);
    }
  );

  // Invariant: a failed current-detail read fails only its own target, without mutating stale data.
  // Owner/canonical suite: session lifecycle batches, mocked only at adapter I/O.
  it.each([false, true])(
    "archives readable targets and reports unreadable targets with dialog=%s",
    async dialog => {
      const unavailable = { ...createdSession, id: "unavailable" };
      vi.mocked(fetchSessionById).mockImplementation(async id => {
        if (id === unavailable.id) throw new Error("Detail unavailable");
        return { ...(dialog ? withSessionProcessSummary(createdSession) : createdSession), id };
      });
      vi.mocked(archiveSession).mockResolvedValue({ ...createdSession, archived_at: "2026-10-30" });
      const { result } = lifecycle();
      act(() => result.current.actions.onArchiveMany?.([unavailable, createdSession]));
      if (dialog) {
        await waitFor(() => expect(result.current.processDialog.open).toBe(true));
        expect(archiveSession).not.toHaveBeenCalled();
        act(() => result.current.processDialog.onChoose("keep"));
      }
      await waitFor(() =>
        expect(result.current.batchResults).toEqual([
          { id: unavailable.id, status: "failed", error: "Detail unavailable" },
          { id: createdSession.id, status: "done" },
        ])
      );
      expect(archiveSession).toHaveBeenCalledTimes(1);
      if (dialog) expect(vi.mocked(archiveSession).mock.calls[0]?.[5]).toBe("keep");
      expect(vi.mocked(archiveSession).mock.calls[0]?.[1]).toBe(createdSession.id);
      expect(toast.error).toHaveBeenCalledWith(
        "1 session archived, 1 failed",
        expect.objectContaining({ description: expect.stringContaining("Detail unavailable") })
      );
    }
  );

  // Invariant: both list flows notify their host only after successful owner-scoped deletion.
  // Owner: session lifecycle mutation; canonical suite: session lifecycle batches.
  it.each([false, true])("reconciles only successful deletes with bulk=%s", async bulk => {
    const onDeleteSuccess = vi.fn();
    vi.mocked(deleteSession).mockRejectedValueOnce(new Error("Busy"));
    const { result } = lifecycle({ onDeleteSuccess });
    act(() => {
      if (bulk) result.current.actions.onDeleteMany?.([createdSession]);
      else result.current.actions.onDelete(createdSession);
    });
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
    act(() => result.current.deleteDialog.onConfirm());
    await waitFor(() => expect(deleteSession).toHaveBeenCalledOnce());
    await waitFor(() => expect(result.current.deleteDialog.isDeleting).toBe(false));
    expect(onDeleteSuccess).not.toHaveBeenCalled();
    vi.mocked(deleteSession).mockResolvedValue(undefined);
    act(() => result.current.deleteDialog.onRetry?.());
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(false));
    expect(onDeleteSuccess).toHaveBeenCalledExactlyOnceWith(createdSession);
  });

  it("deletes each target in its owning profile and workspace", async () => {
    const targets = [
      { ...createdSession, profile_name: "work", workspace_id: "ws_work" },
      {
        ...createdSession,
        id: "personal-session",
        profile_name: "personal",
        workspace_id: "ws_personal",
      },
    ];
    vi.mocked(fetchSessionById).mockImplementation(
      async id => targets.find(session => session.id === id) ?? { ...createdSession, id }
    );
    vi.mocked(deleteSession).mockResolvedValue(undefined);
    const { result } = lifecycle();
    act(() => result.current.actions.onDeleteMany?.(targets));
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
    act(() => result.current.deleteDialog.onConfirm());
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(false));
    expect(vi.mocked(deleteSession).mock.calls).toEqual([
      ["ws_work", createdSession.id, "work"],
      ["ws_personal", "personal-session", "personal"],
    ]);
  });

  // Invariant: unreadable bulk targets fail individually while readable targets proceed.
  // Owner/canonical suite: session lifecycle batches, adapter I/O boundary only.
  it.each(["keep", "terminate"] as const)(
    "Should recover unreadable delete targets with a %s process choice",
    async processes => {
      const unavailable = { ...createdSession, id: "unavailable" };
      vi.mocked(fetchSessionById).mockImplementation(async id => {
        if (id === unavailable.id) throw new Error("Detail unavailable");
        return { ...createdSession, id };
      });
      vi.mocked(deleteSession).mockResolvedValue(undefined);
      const { result } = lifecycle();
      act(() => result.current.actions.onDeleteMany?.([unavailable, createdSession]));
      await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
      act(() => result.current.deleteDialog.onConfirm());
      await waitFor(() =>
        expect(result.current.batchResults).toEqual([
          { id: unavailable.id, status: "failed", error: "Detail unavailable" },
          { id: createdSession.id, status: "done" },
        ])
      );
      expect(deleteSession).toHaveBeenCalledTimes(1);
      expect(vi.mocked(deleteSession).mock.calls[0]?.[1]).toBe(createdSession.id);
      const readsBeforeRetry = vi
        .mocked(fetchSessionById)
        .mock.calls.filter(([id]) => id === unavailable.id).length;
      act(() => result.current.deleteDialog.onRetry?.());
      await waitFor(() =>
        expect(
          vi.mocked(fetchSessionById).mock.calls.filter(([id]) => id === unavailable.id).length
        ).toBeGreaterThan(readsBeforeRetry)
      );
      await waitFor(() =>
        expect(result.current.batchResults[0]).toEqual({
          id: unavailable.id,
          status: "failed",
          error: "Detail unavailable",
        })
      );
      expect(deleteSession).toHaveBeenCalledTimes(1);
      const recovered = withSessionProcessSummary(unavailable);
      vi.mocked(fetchSessionById).mockResolvedValue(recovered);
      act(() => result.current.deleteDialog.onRetry?.());
      await waitFor(() => expect(result.current.batchResults).toEqual([]));
      expect(result.current.deleteDialog.sessions?.map(session => session.id)).toEqual([
        unavailable.id,
      ]);
      expect(result.current.deleteDialog.session?.process_summary).toEqual(
        recovered.process_summary
      );
      expect(deleteSession).toHaveBeenCalledTimes(1);
      act(() => result.current.deleteDialog.onConfirm(processes));
      await waitFor(() => expect(deleteSession).toHaveBeenCalledTimes(2));
      expect(vi.mocked(deleteSession).mock.calls[1]?.[1]).toBe(unavailable.id);
      expect(vi.mocked(deleteSession).mock.calls[1]?.[4]).toBe(processes);
    }
  );

  // Invariant: a mixed delete runs in dependency order. A parent's delete cascades its roster
  // rows, so each selected subagent deletes through its own route first, then its parent; the
  // batch reports once and names both kinds. Owner: lifecycle batch hook, adapter I/O mocked.
  it("Should delete a selected subagent before its selected parent with one receipt", async () => {
    const order: string[] = [];
    vi.mocked(deleteSubagent).mockImplementation(async (_workspace, id) => {
      order.push(`subagent:${id}`);
    });
    vi.mocked(deleteSession).mockImplementation(async (_workspace, id) => {
      order.push(`session:${id}`);
    });
    const scope = {
      workspaceId: createdSession.workspace_id ?? "",
      sessionId: createdSession.id,
      profile: createdSession.profile_name,
    };
    const entry = {
      key: subagentSelectionKey(scope, "sub-1"),
      subagent: {
        id: "sub-1",
        origin: "delegated",
        status: "completed",
        child_session_id: "child-1",
      } as SubagentView,
      scope,
    };
    const selectionChanged = vi.fn();
    const { result } = lifecycle();
    act(() => result.current.actions.onDeleteMany?.([createdSession], selectionChanged, [entry]));
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
    act(() => result.current.deleteDialog.onConfirm());
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(false));

    expect(order).toEqual(["subagent:sub-1", `session:${createdSession.id}`]);
    expect(selectionChanged).toHaveBeenLastCalledWith([]);
    expect(toast.success).toHaveBeenCalledExactlyOnceWith("1 session and 1 subagent deleted");
    expect(toast.error).not.toHaveBeenCalled();
  });

  // Invariant: a parent whose selected subagent did not delete stays. Its delete would cascade the
  // subagent's roster row, and a retry of that row would then fail for good. The parent fails
  // with the reason, both stay selected, and a retry deletes both in dependency order.
  // Owner: lifecycle batch hook, adapter I/O mocked.
  it("Should keep a selected parent while its selected subagent fails to delete", async () => {
    const order: string[] = [];
    vi.mocked(deleteSubagent)
      .mockRejectedValueOnce(new Error("Subagent is busy"))
      .mockImplementation(async (_workspace, id) => {
        order.push(`subagent:${id}`);
      });
    vi.mocked(deleteSession).mockImplementation(async (_workspace, id) => {
      order.push(`session:${id}`);
    });
    const scope = {
      workspaceId: createdSession.workspace_id ?? "",
      sessionId: createdSession.id,
      profile: createdSession.profile_name,
    };
    const entry = {
      key: subagentSelectionKey(scope, "sub-1"),
      subagent: {
        id: "sub-1",
        origin: "delegated",
        status: "completed",
        child_session_id: "child-1",
      } as SubagentView,
      scope,
    };
    const selectionChanged = vi.fn();
    const { result } = lifecycle();
    act(() => result.current.actions.onDeleteMany?.([createdSession], selectionChanged, [entry]));
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
    act(() => result.current.deleteDialog.onConfirm());
    await waitFor(() =>
      expect(result.current.batchResults).toEqual([
        { id: createdSession.id, status: "failed", error: subagentDeleteWithheld() },
      ])
    );
    expect(deleteSession).not.toHaveBeenCalled();
    expect(result.current.deleteDialog.open).toBe(true);
    expect(selectionChanged).toHaveBeenLastCalledWith([createdSession.id, entry.key]);
    expect(toast.success).not.toHaveBeenCalled();

    act(() => result.current.deleteDialog.onConfirm());
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(false));
    expect(order).toEqual(["subagent:sub-1", `session:${createdSession.id}`]);
    expect(selectionChanged).toHaveBeenLastCalledWith([]);
    expect(toast.success).toHaveBeenCalledExactlyOnceWith("1 session and 1 subagent deleted");
  });

  // Invariant: the confirmed process answer reaches every subagent delete of a mixed selection,
  // in the pass around the sessions and in a retry of only the subagents.
  // Owner: lifecycle batch hook, adapter I/O mocked.
  it("Should delete a mixed selection's subagents with the confirmed process choice", async () => {
    vi.mocked(deleteSubagent)
      .mockRejectedValueOnce(new Error("Subagent is busy"))
      .mockResolvedValue(undefined);
    vi.mocked(deleteSession).mockResolvedValue(undefined);
    // The subagent's parent is not selected, so the selected session deletes on the first pass.
    const scope = {
      workspaceId: createdSession.workspace_id ?? "",
      sessionId: "other-parent",
      profile: createdSession.profile_name,
    };
    const entry = {
      key: subagentSelectionKey(scope, "sub-1"),
      subagent: {
        id: "sub-1",
        origin: "delegated",
        status: "completed",
        child_session_id: "child-1",
      } as SubagentView,
      scope,
    };
    const { result } = lifecycle();
    act(() => result.current.actions.onDeleteMany?.([createdSession], vi.fn(), [entry]));
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
    act(() => result.current.deleteDialog.onConfirm("terminate"));
    await waitFor(() => expect(deleteSession).toHaveBeenCalledOnce());
    await waitFor(() => expect(result.current.deleteDialog.isDeleting).toBe(false));
    expect(result.current.deleteDialog.open).toBe(true);

    act(() => result.current.deleteDialog.onRetry?.());
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(false));
    expect(vi.mocked(deleteSubagent).mock.calls.map(call => call[5])).toEqual([
      { processes: "terminate" },
      { processes: "terminate" },
    ]);
  });

  it("deletes independent sessions concurrently, keeps failures selected, and retries only their ids", async () => {
    const targets = [
      createdSession,
      { ...createdSession, id: "second" },
      { ...createdSession, id: "third" },
    ];
    let releaseFirst!: () => void;
    vi.mocked(deleteSession)
      .mockImplementationOnce(
        () =>
          new Promise<void>(resolve => {
            releaseFirst = resolve;
          })
      )
      .mockRejectedValueOnce(new Error("Session is locked"))
      .mockResolvedValueOnce(undefined)
      .mockResolvedValueOnce(undefined);
    const selectionChanged = vi.fn();
    const { result } = lifecycle();
    act(() => result.current.actions.onDeleteMany?.(targets, selectionChanged));
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
    act(() => {
      result.current.deleteDialog.onConfirm();
      result.current.deleteDialog.onConfirm();
    });
    await waitFor(() => expect(deleteSession).toHaveBeenCalledTimes(3));
    expect(result.current.deleteDialog.results?.map(row => row.status)).toEqual([
      "running",
      "failed",
      "done",
    ]);
    expect(result.current.actions.pendingAction).toBe("delete");
    act(() => result.current.deleteDialog.onOpenChange(false));
    expect(result.current.deleteDialog.open).toBe(true);
    await act(async () => releaseFirst());
    await waitFor(() => expect(result.current.deleteDialog.isDeleting).toBe(false));
    expect(vi.mocked(deleteSession).mock.calls.map(call => call[1])).toEqual([
      createdSession.id,
      "second",
      "third",
    ]);
    expect(result.current.deleteDialog.results).toEqual([
      { id: createdSession.id, status: "done" },
      { id: "second", status: "failed", error: "Session is locked" },
      { id: "third", status: "done" },
    ]);
    expect(result.current.deleteDialog.open).toBe(true);
    expect(selectionChanged).toHaveBeenLastCalledWith(["second"]);
    expect(toast.success).not.toHaveBeenCalled();
    expect(toast.error).not.toHaveBeenCalled();
    // Completed targets are gone: retry must read only the remaining failed ID.
    vi.mocked(fetchSessionById).mockImplementation(async id => {
      if (id !== "second") throw new Error("Session not found");
      return { ...createdSession, id };
    });
    act(() => result.current.deleteDialog.onRetry?.());
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(false));
    expect(vi.mocked(deleteSession).mock.calls.map(call => call[1])).toEqual([
      createdSession.id,
      "second",
      "third",
      "second",
    ]);
    expect(selectionChanged).toHaveBeenLastCalledWith([]);
    expect(toast.success).toHaveBeenCalledExactlyOnceWith("3 sessions deleted");
    expect(toast.error).not.toHaveBeenCalled();
    act(() => result.current.deleteDialog.onOpenChange(false));
    expect(toast.success).toHaveBeenCalledTimes(1);
  });

  it("recounts processes from the remaining targets after a partial delete", async () => {
    const withProcesses = { ...createdSession, id: "processful" };
    const withoutProcesses = {
      ...createdSession,
      id: "processless",
      process_summary: {
        supported: true,
        background: 0,
        terminals: 0,
        total: 0,
        ports: [],
      },
    };
    vi.mocked(fetchSessionById).mockImplementation(async id =>
      id === withProcesses.id ? withSessionProcessSummary(withProcesses) : withoutProcesses
    );
    vi.mocked(deleteSession).mockImplementation(async (_workspaceId, id) => {
      if (id === withoutProcesses.id) throw new Error("Session is locked");
    });
    const { result } = lifecycle();

    act(() => result.current.actions.onDeleteMany?.([withProcesses, withoutProcesses]));
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
    expect(result.current.deleteDialog.processCount).toBe(3);

    act(() => result.current.deleteDialog.onConfirm("keep"));

    await waitFor(() =>
      expect(result.current.deleteDialog.results).toEqual([
        { id: withProcesses.id, status: "done" },
        { id: withoutProcesses.id, status: "failed", error: "Session is locked" },
      ])
    );
    expect(result.current.deleteDialog.processCount).toBe(0);
  });

  it("uses confirm-time refreshed rows when recounting remaining processes after a partial delete", async () => {
    const first = { ...createdSession, id: "first-target" };
    const second = { ...createdSession, id: "second-target" };
    let secondRunning = false;
    vi.mocked(fetchSessionById).mockImplementation(async id => {
      if (id === first.id) return withSessionProcessSummary(first);
      return secondRunning ? withSessionProcessSummary(second) : second;
    });
    vi.mocked(deleteSession).mockImplementation(async (_workspaceId, id) => {
      if (id === second.id) throw new Error("Session is locked");
    });
    const { result } = lifecycle();

    act(() => result.current.actions.onDeleteMany?.([first, second]));
    await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
    expect(result.current.deleteDialog.processCount).toBe(3);

    secondRunning = true;
    act(() => result.current.deleteDialog.onConfirm("keep"));

    await waitFor(() =>
      expect(result.current.deleteDialog.results).toEqual([
        { id: first.id, status: "done" },
        { id: second.id, status: "failed", error: "Session is locked" },
      ])
    );
    expect(result.current.deleteDialog.processCount).toBe(3);
  });

  // Feedback invariant: one lifetime-total toast on Close; row errors remain in the dialog.
  // Owner: lifecycle batch coordinator, this existing suite at the adapter I/O boundary.
  it.each([0, 1, 2])(
    "announces %i deleted sessions only when closing a partial result",
    async deletedCount => {
      const deleted = Array.from({ length: deletedCount }, (_, index) => ({
        ...createdSession,
        id: `deleted-${index}`,
      }));
      for (const _session of deleted) vi.mocked(deleteSession).mockResolvedValueOnce(undefined);
      vi.mocked(deleteSession).mockRejectedValueOnce(new Error("Busy"));
      const selectionChanged = vi.fn();
      const { result } = lifecycle();
      act(() =>
        result.current.actions.onDeleteMany?.(
          [...deleted, { ...createdSession, id: "failed" }],
          selectionChanged
        )
      );
      await waitFor(() => expect(result.current.deleteDialog.open).toBe(true));
      act(() => result.current.deleteDialog.onConfirm());
      await waitFor(() =>
        expect(result.current.deleteDialog.results).toEqual([
          ...deleted.map(session => ({ id: session.id, status: "done" })),
          { id: "failed", status: "failed", error: "Busy" },
        ])
      );
      expect(result.current.deleteDialog.open).toBe(true);
      expect(toast.success).not.toHaveBeenCalled();
      expect(toast.error).not.toHaveBeenCalled();
      act(() => result.current.deleteDialog.onOpenChange(false));
      expect(result.current.deleteDialog.open).toBe(false);
      expect(selectionChanged).toHaveBeenLastCalledWith(["failed"]);
      if (deletedCount === 0) expect(toast.success).not.toHaveBeenCalled();
      else
        expect(toast.success).toHaveBeenCalledExactlyOnceWith(
          `${deletedCount} ${deletedCount === 1 ? "session" : "sessions"} deleted`
        );
      expect(toast.error).not.toHaveBeenCalled();
      act(() => result.current.deleteDialog.onOpenChange(false));
      expect(toast.success).toHaveBeenCalledTimes(deletedCount > 0 ? 1 : 0);
    }
  );

  it.each([true, false])(
    "Should ask about live descendants before a row stop (include %s)",
    async include => {
      vi.mocked(listSessionDescendants).mockResolvedValue([
        { ...createdSession, id: "member", state: "starting" },
        { ...createdSession, id: "done", state: "stopped" },
      ]);
      const { result } = lifecycle();
      act(() => result.current.actions.onStop(createdSession));
      await waitFor(() => expect(result.current.processDialog.open).toBe(true));
      expect(result.current.processDialog.childSessions).toMatchObject({
        count: 1,
        included: true,
      });
      expect(stopSession).not.toHaveBeenCalled();
      act(() => result.current.processDialog.onChoose(undefined, include));
      await waitFor(() =>
        expect(stopSession).toHaveBeenCalledExactlyOnceWith(
          WORKSPACE_ID,
          createdSession.id,
          "default",
          { wait: undefined, ...(include ? { includeChildren: true } : {}) }
        )
      );
    }
  );

  it("stops eligible independent sessions concurrently and announces verified completion once", async () => {
    const stopped = { ...createdSession, id: "stopped", state: "stopped" as const };
    const starting = {
      ...createdSession,
      id: "starting",
      workspace_id: "ws_beta",
      profile_name: "studio",
      state: "starting" as const,
    };
    let release!: (value: Awaited<ReturnType<typeof stopSession>>) => void;
    vi.mocked(stopSession)
      .mockImplementationOnce(
        () =>
          new Promise(resolve => {
            release = resolve;
          })
      )
      .mockResolvedValueOnce({
        session_id: "starting",
        status: "stopped",
        state: "stopped",
        verified: true,
        escalated: false,
        stop_cause: "user_requested",
      });
    const { result } = lifecycle();
    act(() =>
      result.current.actions.onStopMany?.([
        createdSession,
        stopped,
        starting,
        { ...stopped, id: "archived", archived_at: "2026-09-11" },
      ])
    );
    await waitFor(() => expect(stopSession).toHaveBeenCalledTimes(2));
    expect(stopSession).toHaveBeenCalledWith(WORKSPACE_ID, createdSession.id, "default", {
      wait: true,
    });
    await act(async () =>
      release({
        session_id: createdSession.id,
        status: "stopped",
        state: "stopped",
        verified: true,
        escalated: false,
        stop_cause: "user_requested",
      })
    );
    await waitFor(() =>
      // The sessions the verb does not apply to are named with why, not dropped silently.
      expect(toast.success).toHaveBeenCalledExactlyOnceWith("2 sessions stopped", {
        description: "2 skipped: 2 not running.",
      })
    );
    expect(vi.mocked(stopSession).mock.calls).toEqual([
      [WORKSPACE_ID, createdSession.id, "default", { wait: true }],
      ["ws_beta", "starting", "studio", { wait: true }],
    ]);
  });

  it("explains a batch that applies to none of the selection, by reason", async () => {
    const stopped = { ...createdSession, id: "stopped", state: "stopped" as const };
    const archivedLive = { ...createdSession, id: "archived-live", archived_at: "2026-09-11" };
    const { result } = lifecycle();
    act(() => result.current.actions.onStopMany?.([stopped, archivedLive]));
    await waitFor(() =>
      expect(toast.info).toHaveBeenCalledExactlyOnceWith("No sessions stopped", {
        description: "2 skipped: 1 not running, 1 archived.",
      })
    );
    expect(stopSession).not.toHaveBeenCalled();
    expect(toast.success).not.toHaveBeenCalled();
  });

  // Invariant: a stop batch hands its receipts to `onSettled` only once it ran. A canceled
  // processes confirmation never reports, so work that joins the batch (a selection's subagent
  // half) never starts. Owner: lifecycle batch hook, adapter I/O mocked.
  it("reports a confirmed stop batch to onSettled and never a canceled one", async () => {
    const live = withSessionProcessSummary(createdSession);
    vi.mocked(fetchSessionById).mockImplementation(async id =>
      withSessionProcessSummary({ ...createdSession, id })
    );
    vi.mocked(stopSession).mockResolvedValue({
      session_id: createdSession.id,
      status: "stopped",
      state: "stopped",
      verified: true,
      escalated: false,
      stop_cause: "user_requested",
    });
    const onSettled = vi.fn();
    const { result } = lifecycle();

    act(() => result.current.actions.onStopMany?.([live], onSettled));
    await waitFor(() => expect(result.current.processDialog.open).toBe(true));
    act(() => result.current.processDialog.onOpenChange(false));
    expect(onSettled).not.toHaveBeenCalled();
    expect(stopSession).not.toHaveBeenCalled();

    act(() => result.current.actions.onStopMany?.([live], onSettled));
    await waitFor(() => expect(result.current.processDialog.open).toBe(true));
    act(() => result.current.processDialog.onChoose("keep"));
    await waitFor(() =>
      expect(onSettled).toHaveBeenCalledExactlyOnceWith([{ id: createdSession.id, status: "done" }])
    );
    expect(stopSession).toHaveBeenCalledOnce();
  });

  it("does not announce an unverified stop as stopped", async () => {
    vi.mocked(stopSession).mockResolvedValue({
      session_id: createdSession.id,
      status: "stopping",
      state: "stopping",
      verified: false,
      escalated: false,
      attention: "Stop is still pending",
      stop_cause: "user_requested",
    });
    const { result } = lifecycle();
    act(() => result.current.actions.onStopMany?.([createdSession]));
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith("Couldn't stop 1 session", {
        description: "Created session: Stop is still pending",
      })
    );
    expect(toast.success).not.toHaveBeenCalled();
    expect(result.current.batchResults[0]?.status).toBe("failed");
  });

  it("archives and unarchives only eligible rows with one toast per batch", async () => {
    const stopped = { ...createdSession, id: "stopped", state: "stopped" as const };
    const archived = { ...stopped, id: "archived", archived_at: "2026-09-11" };
    vi.mocked(archiveSession).mockResolvedValue(archived);
    vi.mocked(unarchiveSession).mockResolvedValue(stopped);
    const { result } = lifecycle();
    const child = {
      ...stopped,
      id: "child",
      lineage: {
        kind: "spawn" as const,
        spawn_role: "subagent" as const,
        parent_session_id: "stopped",
        root_session_id: "stopped",
        spawn_depth: 1,
        auto_stop_on_parent: false,
        notify_creator: false,
        spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
        permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
      },
    };
    // A settled subagent session archives on its own; a live one follows its parent.
    const liveChild = {
      ...child,
      id: "live-child",
      state: "active" as const,
      activity: { turn_id: "turn-1" } as SessionPayload["activity"],
    };
    act(() =>
      result.current.actions.onArchiveMany?.([createdSession, stopped, archived, child, liveChild])
    );
    await waitFor(() =>
      expect(toast.success).toHaveBeenCalledWith("3 sessions archived", {
        description: "2 skipped: 1 already archived, 1 child session follows its parent.",
        action: { label: "Undo", onClick: expect.any(Function) },
      })
    );
    // Every row archives through the stop-first operation, so a stopped parent with a
    // still-live subagent session archives too.
    expect(archiveSession).toHaveBeenCalledTimes(3);
    expect(archiveSession).toHaveBeenNthCalledWith(
      3,
      WORKSPACE_ID,
      "child",
      createdSession.profile_name,
      undefined,
      true
    );
    expect(archiveSession).toHaveBeenNthCalledWith(
      1,
      WORKSPACE_ID,
      createdSession.id,
      createdSession.profile_name,
      undefined,
      true
    );
    expect(archiveSession).toHaveBeenNthCalledWith(
      2,
      WORKSPACE_ID,
      "stopped",
      createdSession.profile_name,
      undefined,
      true
    );
    act(() => result.current.actions.onUnarchiveMany?.([createdSession, stopped, archived]));
    await waitFor(() =>
      expect(toast.success).toHaveBeenCalledWith("1 session unarchived", {
        description: "2 skipped: 2 not archived.",
      })
    );
    expect(unarchiveSession).toHaveBeenCalledExactlyOnceWith(
      WORKSPACE_ID,
      "archived",
      createdSession.profile_name
    );
  });

  it("archives a mixed selection with per-session outcomes when one stop fails", async () => {
    const live = { ...createdSession, id: "sess-live", state: "active" as const };
    const stopped = { ...createdSession, id: "sess-stopped", state: "stopped" as const };
    const failing = {
      ...createdSession,
      id: "sess-failing",
      name: "Failing session",
      state: "active" as const,
    };
    vi.mocked(archiveSession).mockImplementation(async (_workspaceId, id) => {
      if (id === failing.id) throw new Error("stop before archiving failed");
      return { ...createdSession, id, state: "stopped", archived_at: "2026-08-04T12:00:00Z" };
    });
    const { result } = lifecycle();

    act(() => result.current.actions.onArchiveMany?.([live, failing, stopped]));

    await waitFor(() =>
      expect(result.current.batchResults).toEqual([
        { id: live.id, status: "done" },
        { id: failing.id, status: "failed", error: "stop before archiving failed" },
        { id: stopped.id, status: "done" },
      ])
    );
    const stopFlags = vi
      .mocked(archiveSession)
      .mock.calls.map(([, id, , , stop]) => [id, stop] as const);
    expect(stopFlags).toEqual([
      [live.id, true],
      [failing.id, true],
      [stopped.id, true],
    ]);
    // Successes are counted and each failure names its session.
    expect(toast.error).toHaveBeenCalledExactlyOnceWith("2 sessions archived, 1 failed", {
      description: "Failing session: stop before archiving failed",
      action: { label: "Undo", onClick: expect.any(Function) },
    });
    expect(toast.success).not.toHaveBeenCalled();

    // Undo restores the two archived sessions and leaves the failed one alone.
    vi.mocked(unarchiveSession).mockImplementation(async (_workspaceId, id) => ({
      ...createdSession,
      id,
    }));
    const receipt = vi.mocked(toast.error).mock.calls[0]?.[1] as unknown as {
      action: { onClick: () => void };
    };
    act(() => receipt.action.onClick());
    await waitFor(() =>
      expect(toast.success).toHaveBeenCalledExactlyOnceWith("2 sessions unarchived", {
        description: undefined,
      })
    );
    expect(vi.mocked(unarchiveSession).mock.calls.map(call => call[1])).toEqual([
      live.id,
      stopped.id,
    ]);
  });

  /** Holds each adapter call by session id until the test settles it. */
  function heldAdapter() {
    const calls = new Map<string, { resolve: () => void; reject: (error: Error) => void }>();
    const execute = (_workspace: string, id: string) =>
      new Promise<SessionPayload>((resolve, reject) => {
        calls.set(id, { resolve: () => resolve({ ...createdSession, id }), reject });
      });
    return { calls, execute };
  }
  function independent(prefix: string, count: number, extra: Partial<SessionPayload> = {}) {
    return Array.from({ length: count }, (_, index) => ({
      ...createdSession,
      id: `${prefix}-${index}`,
      name: `${prefix} ${index}`,
      lineage: {
        ...createdSession.lineage,
        kind: "provenance",
        parent_session_id: `${prefix}-parent-${index}`,
        root_session_id: `${prefix}-parent-${index}`,
      },
      ...extra,
    })) as SessionPayload[];
  }
  const parkedExtra = {
    state: "stopped" as const,
    later: { parked_at: "2026-08-01T12:00:00Z", pending_messages: 0 },
  };
  const families = {
    "make-top-level": {
      adapter: clearSessionParent,
      targets: () => independent("nested", 4),
      invoke: (actions: SessionLifecycleActionHandlers, targets: readonly SessionPayload[]) =>
        actions.onMakeTopLevelMany?.(targets),
    },
    "back-from-later": {
      adapter: resumeSessionFromLater,
      targets: () => independent("parked", 4, parkedExtra),
      invoke: (actions: SessionLifecycleActionHandlers, targets: readonly SessionPayload[]) =>
        actions.onBackFromLaterMany?.(targets),
    },
    unarchive: {
      adapter: unarchiveSession,
      targets: () => independent("archived", 4, { archived_at: "2026-09-11" }),
      invoke: (actions: SessionLifecycleActionHandlers, targets: readonly SessionPayload[]) =>
        actions.onUnarchiveMany?.(targets),
    },
  } as const;
  type Family = keyof typeof families;
  const mockHeld = (family: Family) => {
    const held = heldAdapter();
    vi.mocked(families[family].adapter).mockImplementation(held.execute);
    return held;
  };

  // Invariant: every target a parallel batch is executing reports progress; queued and settled
  // targets do not, and the lock holds until the whole batch settles.
  // Owner/canonical suite: lifecycle batch hook, mocked only at adapter I/O.
  it.each(["make-top-level", "back-from-later"] as const)(
    "Should report each running %s target as pending",
    async family => {
      const held = mockHeld(family);
      const targets = families[family].targets();
      const [first, second, third, fourth] = targets.map(target => target.id);
      const { result } = lifecycle();
      act(() => families[family].invoke(result.current.actions, targets));
      await waitFor(() => expect(families[family].adapter).toHaveBeenCalledTimes(3));
      await waitFor(() =>
        expect(result.current.actions.pendingSessionIds).toEqual([first, second, third])
      );
      await act(async () => held.calls.get(second!)!.reject(new Error("Denied")));
      await waitFor(() =>
        expect(result.current.actions.pendingSessionIds).toEqual([first, third, fourth])
      );
      await act(async () => held.calls.get(first!)!.resolve());
      await waitFor(() =>
        expect(result.current.actions.pendingSessionIds).toEqual([third, fourth])
      );
      expect(result.current.actions.pendingAction).toBe(family);
      await act(async () => {
        held.calls.get(third!)!.resolve();
        held.calls.get(fourth!)!.resolve();
      });
      await waitFor(() => expect(result.current.actions.pendingAction).toBeNull());
      expect(result.current.actions.pendingSessionIds).toEqual([]);
    }
  );

  // Invariant: lifecycle, Later and menu batch families share one synchronous admission, so a
  // second batch invoked in the same turn starts no mutation; a batch after settlement runs.
  // Owner/canonical suite: lifecycle batch hook, mocked only at adapter I/O.
  it.each([
    ["back-from-later", "make-top-level"],
    ["make-top-level", "back-from-later"],
    ["unarchive", "make-top-level"],
    ["make-top-level", "unarchive"],
    ["unarchive", "back-from-later"],
    ["back-from-later", "unarchive"],
  ] as const)("Should admit only %s when %s starts in the same turn", async (first, second) => {
    const held = mockHeld(first);
    const later = mockHeld(second);
    const firstTargets = families[first].targets();
    const secondTargets = families[second].targets();
    const { result } = lifecycle();
    act(() => {
      families[first].invoke(result.current.actions, firstTargets);
      families[second].invoke(result.current.actions, secondTargets);
    });
    await waitFor(() => expect(families[first].adapter).toHaveBeenCalledTimes(3));
    act(() => families[second].invoke(result.current.actions, secondTargets));
    expect(families[second].adapter).not.toHaveBeenCalled();
    for (let settled = 0; settled < firstTargets.length; settled++) {
      await waitFor(() => expect(held.calls.size).toBeGreaterThan(settled));
      await act(async () => held.calls.get(firstTargets[settled]!.id)!.resolve());
    }
    await waitFor(() => expect(result.current.actions.pendingAction).toBeNull());
    expect(families[second].adapter).not.toHaveBeenCalled();
    act(() => families[second].invoke(result.current.actions, secondTargets));
    await waitFor(() => expect(families[second].adapter).toHaveBeenCalledTimes(3));
    await act(async () => {
      for (const call of later.calls.values()) call.resolve();
    });
    await waitFor(() => expect(later.calls.size).toBe(secondTargets.length));
    await act(async () => {
      for (const call of later.calls.values()) call.resolve();
    });
    await waitFor(() => expect(result.current.actions.pendingAction).toBeNull());
  });

  // Invariant: a singular nest or Make top-level and a batch detach share one lineage boundary:
  // a held singular reparent blocks the batch until it settles, and a running batch declines
  // singular reparents, including a nest toast's Undo.
  // Owner/canonical suite: lifecycle batch hook, mocked only at adapter I/O.
  it("Should keep singular reparents and batch detach from overlapping", async () => {
    const held = mockHeld("make-top-level");
    vi.mocked(setSessionParent).mockResolvedValue(createdSession);
    const [single, ...batch] = independent("nested", 3);
    const { result } = lifecycle();
    act(() => result.current.actions.onAdopt?.(createdSession, single!));
    await waitFor(() => expect(toast.success).toHaveBeenCalledTimes(1));
    const undo = vi.mocked(toast.success).mock.calls[0]?.[1] as {
      action: { onClick: () => void };
    };
    act(() => result.current.actions.onMakeTopLevel?.(single!));
    await waitFor(() => expect(clearSessionParent).toHaveBeenCalledTimes(1));
    act(() => result.current.actions.onMakeTopLevelMany?.(batch));
    expect(clearSessionParent).toHaveBeenCalledTimes(1);
    expect(result.current.actions.pendingAction).toBeNull();

    await act(async () => held.calls.get(single!.id)!.resolve());
    await waitFor(() => expect(toast.success).toHaveBeenCalledTimes(2));
    act(() => result.current.actions.onMakeTopLevelMany?.(batch));
    await waitFor(() => expect(clearSessionParent).toHaveBeenCalledTimes(3));
    act(() => {
      result.current.actions.onMakeTopLevel?.(single!);
      result.current.actions.onAdopt?.(single!, batch[0]!);
      undo.action.onClick();
    });
    expect(clearSessionParent).toHaveBeenCalledTimes(3);
    expect(setSessionParent).toHaveBeenCalledTimes(1);
    await act(async () => {
      for (const target of batch) held.calls.get(target.id)!.resolve();
    });
    await waitFor(() => expect(result.current.actions.pendingAction).toBeNull());
  });

  // Invariant: the lineage boundary covers only lineage work: a running non-lineage batch leaves
  // single Make top-level available, and a pending single reparent leaves Mark seen available.
  // Owner/canonical suite: lifecycle batch hook, mocked only at adapter I/O.
  it("Should leave single lineage moves and non-lineage batches independent", async () => {
    const unarchiving = mockHeld("unarchive");
    const detaching = mockHeld("make-top-level");
    vi.mocked(markSessionSeen).mockImplementation(async (_workspace, id) => ({
      ...createdSession,
      id,
    }));
    const [single] = independent("nested", 1);
    const { result } = lifecycle();
    act(() => result.current.actions.onUnarchiveMany?.(families.unarchive.targets()));
    await waitFor(() => expect(unarchiveSession).toHaveBeenCalledTimes(3));
    act(() => result.current.actions.onMakeTopLevel?.(single!));
    await waitFor(() => expect(clearSessionParent).toHaveBeenCalledTimes(1));
    await act(async () => {
      for (const call of unarchiving.calls.values()) call.resolve();
    });
    await waitFor(() => expect(unarchiving.calls.size).toBe(4));
    await act(async () => {
      for (const call of unarchiving.calls.values()) call.resolve();
    });
    await waitFor(() => expect(result.current.actions.pendingAction).toBeNull());
    act(() =>
      result.current.actions.onMarkSeenMany?.([
        { ...createdSession, id: "seen-0", attention_dismissible: true },
      ])
    );
    await waitFor(() => expect(markSessionSeen).toHaveBeenCalledTimes(1));
    await act(async () => detaching.calls.get(single!.id)!.resolve());
    await waitFor(() => expect(result.current.actions.pendingAction).toBeNull());
  });
});
