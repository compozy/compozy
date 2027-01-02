import { toTimelineParts } from "@compozy/client-core/transcript";

import { isSessionUnavailable } from "../session-api-errors";
import { toReadonlyThreadMessages } from "../../lib/session-thread-repository";
import { fetchSessionTranscriptOutline, searchSessionTranscript } from "../session-navigation-api";
import { QueryClient } from "@tanstack/react-query";
import type { ComputerId } from "@/lib/computer-scope";
import {
  sessionClarificationsOptions,
  sessionCommandsOptions,
  sessionGoalOptions,
  sessionInputsOptions,
  sessionUsageOptions,
  sessionUsageTurnsOptions,
} from "../../lib/query-options";
import { sessionLinkedWorkOptions } from "../../lib/session-linked-work-options";
import { sessionSidesOptions } from "../../lib/session-side-query-options";
import {
  archiveStoppedSessions,
  archiveSessionTree,
  deleteSessionTree,
  listSessionDescendants,
} from "../session-archive-api";
import {
  createSessionFolder,
  deleteSessionFolder,
  fetchSessionFolders,
  moveSessionToFolder,
  renameSessionFolder,
  reorderPinnedSessions,
  reorderSessionFolders,
  reorderSessions,
} from "../session-folders-api";
import { moveSessionToLater, resumeSessionFromLater } from "../session-later-api";
import { searchSessions } from "../session-search-api";
import { deleteSessionSide, SessionSideDeletePartialError } from "../session-side-api";
import { markSessionSeen, markSessionsSeen } from "../session-mark-seen-api";
import { markSessionNoticeSeen } from "../session-notice-seen-api";
import { setSessionPinned } from "../session-pin-api";
import {
  archiveSubagent,
  cancelSubagent,
  deleteSubagent,
  deleteSubagentOfChildSession,
  fetchSessionSubagents,
  renameSubagent,
  unarchiveSubagent,
} from "../subagent-api";
import {
  createWorkspaceFolder,
  deleteWorkspaceFolder,
  fetchWorkspaceLayout,
  moveWorkspace,
  renameWorkspaceFolder,
  reorderWorkspaceFolders,
  reorderWorkspaces,
} from "../workspace-layout-api";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  expectFetchRequest,
  fetchRequest,
  mockEmptyResponse,
  mockJsonResponse,
} from "@/test/fetch-test-utils";
import {
  SessionApiError,
  SessionGoalCommandError,
  SessionNotFoundError,
  buildSessionStreamUrl,
  archiveSession,
  cancelQueuedSessionPrompt,
  cancelSessionPrompt,
  clearSessionRuntime,
  clearSessionConversation,
  clearSessionParent,
  compactSession,
  createSession,
  deleteSession,
  fetchSession,
  fetchSessionEvents,
  fetchSessionInputs,
  fetchSessionRecap,
  fetchSessionInheritedTranscript,
  fetchSessionTranscript,
  mutateSessionGoal,
  fetchSessions,
  repairSession,
  renameSession,
  promoteSessionInputToSteer,
  replaceSessionInput,
  isAuthoritativeRewindRefusal,
  listSessionCheckpoints,
  previewSessionRewind,
  recoverCheckoutRewind,
  rewindSession,
  sendSessionPrompt,
  setSessionParent,
  setSessionRuntime,
  stopSession,
  unarchiveSession,
} from "../session-api";
import {
  expectedActiveGroupLabelIds,
  fetchSessionCatalogPage,
  fetchSessionFacets,
  fetchSessionRows,
  validateSourceGroupedBuckets,
} from "../session-catalog-api";
import { validateSourceGroupedHeadPage } from "../../lib/session-catalog-label-contract";
import { fetchSessionCommands, invokeSessionCommand } from "../session-command-api";
import { cancelSessionMonitor, fetchSessionMonitors } from "../session-monitor-api";
import {
  fetchSessionProcesses,
  terminateProcesses,
  terminateSessionProcesses,
} from "../session-processes-api";
import { searchSessionFiles } from "../session-files-api";
import { createMswFetch } from "@/test/msw-fetch";
import { sessionContextHandlers } from "../../mocks/context-handlers";
import { primarySessionFixture } from "../../mocks/fixtures";
import {
  sessionContextTurnsFixture,
  sessionContextUsageFixture,
} from "../../mocks/context-fixtures";
import { fetchSessionUsage, fetchSessionUsageTurns } from "../session-history-api";
import {
  fetchComponentToolApproval,
  fetchSessionComponentActions,
  fetchSessionComponentLibrary,
  resolveComponentToolApproval,
  resolveSessionComponent,
  runSessionComponentAction,
} from "../session-component-api";
import {
  admitSessionComponentLiveEvent,
  closeSessionComponentLive,
  openSessionComponentLive,
  openSessionComponentLiveStream,
  type SessionComponentLiveTarget,
} from "../session-component-live-api";
import { createStreamEventSource, type StreamEventSource } from "@/lib/ticketed-event-source";

vi.mock("@/lib/ticketed-event-source", async importOriginal => ({
  ...(await importOriginal<typeof import("@/lib/ticketed-event-source")>()),
  createStreamEventSource: vi.fn(),
}));

const mockSession = {
  id: "sess-001",
  name: "Test Session",
  agent_name: "claude-agent",
  workspace_id: "ws_alpha",
  workspace_path: "/tmp/test",
  state: "active",
  created_at: "2026-04-01T00:00:00Z",
  updated_at: "2026-04-01T01:00:00Z",
};
const WORKSPACE_ID = mockSession.workspace_id;

const mockRepair = {
  session_id: "sess-001",
  issues: [
    {
      code: "event_sequence_gap",
      severity: "warning",
      turn_id: "turn-1",
      detail: "gap before sequence 4",
    },
  ],
  actions: [
    {
      code: "append_terminal_error",
      turn_id: "turn-1",
      event_id: "ev-repair-1",
      persisted: false,
    },
  ],
  persisted: false,
};

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn());
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("fetchSessions", () => {
  it("Should send repeated row IDs with the list scope and optional projections", async () => {
    const result = { sessions: [mockSession], missing: ["absent"] };
    mockJsonResponse(result);
    const controller = new AbortController();
    const ids = [mockSession.id, "absent", mockSession.id];
    await expect(
      fetchSessionRows(
        {
          workspace_id: "ws_alpha",
          profile: "work",
          session_id: ids,
          include_health: true,
          include_capabilities: false,
        },
        controller.signal
      )
    ).resolves.toEqual(result);
    const url = new URL(fetchRequest().url);
    expect(url.pathname).toBe("/api/sessions/rows");
    expect(url.searchParams.getAll("session_id")).toEqual(ids);
    expect(url.searchParams.get("workspace_id")).toBe("ws_alpha");
    expect(url.searchParams.get("profile")).toBe("work");
    expect(url.searchParams.get("include_health")).toBe("true");
    expect(url.searchParams.get("include_capabilities")).toBe("false");
  });

  it("preserves the counted page envelope", async () => {
    const sessions = [mockSession, { ...mockSession, id: "sess-002", name: "Second" }];
    const response = {
      sessions,
      page: { has_more: true, limit: 2, next_cursor: "cursor-2", total: 205 },
    };
    mockJsonResponse(response);

    const result = await fetchSessions();

    expect(result).toEqual(response);
    expect(result.page.total).toBe(205);
    await expectFetchRequest({
      path: "/api/sessions?all_workspaces=true&include_capabilities=false",
    });
  });

  it("passes abort signal to fetch", async () => {
    mockJsonResponse({ sessions: [], page: { has_more: false, limit: 50, total: 0 } });

    const controller = new AbortController();
    await fetchSessions({}, controller.signal);

    await expectFetchRequest({
      path: "/api/sessions?all_workspaces=true&include_capabilities=false",
      signal: controller.signal,
    });
  });

  it("forwards stable filters and the opaque cursor", async () => {
    mockJsonResponse({ sessions: [], page: { has_more: false, limit: 25, total: 0 } });

    await fetchSessions({
      workspace_id: "ws_alpha",
      agent: "claude-agent",
      state: "active",
      resumable: true,
      archive: "only",
      exclude_root: "sess-moving",
      sort: "last_activity",
      cursor: "cursor-1",
      limit: 25,
    });

    const url = new URL(fetchRequest().url);
    expect(url.pathname).toBe("/api/sessions");
    expect(Object.fromEntries(url.searchParams)).toEqual({
      agent: "claude-agent",
      archive: "only",
      cursor: "cursor-1",
      exclude_root: "sess-moving",
      include_capabilities: "false",
      limit: "25",
      resumable: "true",
      sort: "last_activity",
      state: "active",
      workspace_id: "ws_alpha",
    });
  });

  it("omits blank and undefined filters", async () => {
    mockJsonResponse({ sessions: [], page: { has_more: false, limit: 50, total: 0 } });

    await fetchSessions({ workspace_id: "   ", q: undefined });

    await expectFetchRequest({
      path: "/api/sessions?all_workspaces=true&include_capabilities=false",
    });
  });

  it("throws on non-ok response", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(new Response(null, { status: 500 }));

    await expect(fetchSessions()).rejects.toThrow("Failed to fetch sessions: 500");
  });

  it("rejects legacy HTTP 200 catalog responses missing requested label projection fields while keeping ordinary reads working", async () => {
    // Ordinary reads (including include_labels alone) continue working against a legacy peer.
    mockJsonResponse({
      sessions: [mockSession],
      page: { has_more: false, limit: 50, total: 1 },
    });
    await expect(fetchSessionCatalogPage({ include_labels: true })).resolves.toMatchObject({
      sessions: [mockSession],
    });

    // Missing label_catalog_revision on a scoped label read is rejected as unsupported.
    mockJsonResponse({
      sessions: [{ ...mockSession, label_root_id: mockSession.id }],
      page: { has_more: false, limit: 50, unit: "thread" },
    });
    await expect(
      fetchSessionCatalogPage({
        label_catalog_revision: "c4",
        label_view: "threads",
        unlabeled: true,
      })
    ).rejects.toMatchObject({ status: 503, code: "session_labels_unsupported" });

    // Mismatched label_catalog_revision is rejected with 409 revision mismatch.
    mockJsonResponse({
      sessions: [{ ...mockSession, label_root_id: mockSession.id }],
      label_catalog_revision: "c3",
      page: { has_more: false, limit: 50, unit: "thread" },
    });
    await expect(
      fetchSessionCatalogPage({
        label_catalog_revision: "c4",
        label_view: "threads",
        unlabeled: true,
      })
    ).rejects.toMatchObject({ status: 409, code: "session_label_revision_mismatch" });

    // Missing thread unit on a threads query is rejected.
    mockJsonResponse({
      sessions: [{ ...mockSession, label_root_id: mockSession.id }],
      label_catalog_revision: "c4",
      page: { has_more: false, limit: 50 },
    });
    await expect(
      fetchSessionCatalogPage({
        label_catalog_revision: "c4",
        label_view: "threads",
        unlabeled: true,
      })
    ).rejects.toMatchObject({ status: 503, code: "session_labels_unsupported" });

    // Missing label_buckets on a grouped page or facets query is rejected.
    mockJsonResponse({
      sessions: [{ ...mockSession, label_root_id: mockSession.id }],
      label_catalog_revision: "c4",
      page: { has_more: false, limit: 50, unit: "thread" },
    });
    await expect(
      fetchSessionCatalogPage({
        label_catalog_revision: "c4",
        label_view: "threads",
        label_group_by: "lg-prio",
      })
    ).rejects.toMatchObject({ status: 503, code: "session_labels_unsupported" });

    mockJsonResponse({
      label_catalog_revision: "c4",
      facets: {
        all: 1,
        needs_you: 0,
        working: 0,
        idle: 1,
        finished: 0,
        instances_needing_attention: 0,
        terminal_approvals: 0,
        board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 1 },
      },
      by_workspace: [],
      by_profile: [],
    });
    await expect(
      fetchSessionFacets({ label_catalog_revision: "c4", label_group_by: "lg-prio" })
    ).rejects.toMatchObject({ status: 503, code: "session_labels_unsupported" });

    // Missing label_root_id or missing label_sort_key on a label-sorted read is rejected.
    mockJsonResponse({
      sessions: [mockSession],
      label_catalog_revision: "c4",
      page: { has_more: false, limit: 50, unit: "thread" },
    });
    await expect(
      fetchSessionCatalogPage({
        label_catalog_revision: "c4",
        label_view: "threads",
        unlabeled: true,
      })
    ).rejects.toMatchObject({ status: 503, code: "session_labels_unsupported" });

    mockJsonResponse({
      sessions: [{ ...mockSession, label_root_id: mockSession.id }],
      label_catalog_revision: "c4",
      page: { has_more: false, limit: 50, unit: "thread" },
    });
    await expect(
      fetchSessionCatalogPage({
        label_catalog_revision: "c4",
        label_view: "threads",
        label_sort_group: "lg-prio",
        sort: "label",
      })
    ).rejects.toMatchObject({ status: 503, code: "session_labels_unsupported" });

    // Plural unit "threads" is rejected: Go emits singular "thread".
    mockJsonResponse({
      sessions: [{ ...mockSession, label_root_id: mockSession.id }],
      label_catalog_revision: "c4",
      page: { has_more: false, limit: 50, unit: "threads" },
    });
    await expect(
      fetchSessionCatalogPage({
        label_catalog_revision: "c4",
        label_view: "threads",
        unlabeled: true,
      })
    ).rejects.toMatchObject({ status: 503, code: "session_labels_unsupported" });

    // Invalid label_sort_key fields (root mismatch, empty created_at, non-boolean archived, non-numeric position) are rejected.
    for (const invalidSortKey of [
      {
        value_id: "ll-urgent",
        position: 0,
        archived: false,
        root_id: "other-root",
        created_at: mockSession.created_at,
      },
      {
        value_id: "ll-urgent",
        position: 0,
        archived: false,
        root_id: mockSession.id,
        created_at: "",
      },
      {
        value_id: "ll-urgent",
        position: "0",
        archived: false,
        root_id: mockSession.id,
        created_at: mockSession.created_at,
      },
      {
        value_id: "ll-urgent",
        position: 0,
        archived: "false",
        root_id: mockSession.id,
        created_at: mockSession.created_at,
      },
    ]) {
      mockJsonResponse({
        sessions: [
          {
            ...mockSession,
            label_root_id: mockSession.id,
            label_sort_key: invalidSortKey,
          },
        ],
        label_catalog_revision: "c4",
        page: { has_more: false, limit: 50, unit: "thread" },
      });
      await expect(
        fetchSessionCatalogPage({
          label_catalog_revision: "c4",
          label_view: "threads",
          label_sort_group: "lg-prio",
          sort: "label",
        })
      ).rejects.toMatchObject({ status: 503, code: "session_labels_unsupported" });
    }

    // Child-only search sorted by label must include its contextual root owner with a valid label_sort_key.
    const childOnlySession = {
      ...mockSession,
      id: "sess-child",
      label_root_id: "sess-root",
      label_sort_key: {
        value_id: "ll-urgent",
        position: 0,
        archived: false,
        root_id: "sess-root",
        created_at: mockSession.created_at,
      },
    };
    const rootContextWithoutKey = {
      ...mockSession,
      id: "sess-root",
      label_root_id: "sess-root",
    };
    const rootContextWithKey = {
      ...rootContextWithoutKey,
      label_sort_key: {
        value_id: "ll-urgent",
        position: 0,
        archived: false,
        root_id: "sess-root",
        created_at: mockSession.created_at,
      },
    };

    mockJsonResponse({
      sessions: [childOnlySession],
      ancestors: [],
      label_catalog_revision: "c4",
      page: { has_more: false, limit: 50, unit: "thread" },
    });
    await expect(
      fetchSessionCatalogPage({
        label_catalog_revision: "c4",
        label_view: "threads",
        label_sort_group: "lg-prio",
        sort: "label",
        include_ancestors: true,
        q: "child-hit",
      })
    ).rejects.toMatchObject({ status: 503, code: "session_labels_unsupported" });

    mockJsonResponse({
      sessions: [childOnlySession],
      ancestors: [rootContextWithoutKey],
      label_catalog_revision: "c4",
      page: { has_more: false, limit: 50, unit: "thread" },
    });
    await expect(
      fetchSessionCatalogPage({
        label_catalog_revision: "c4",
        label_view: "threads",
        label_sort_group: "lg-prio",
        sort: "label",
        include_ancestors: true,
        q: "child-hit",
      })
    ).rejects.toMatchObject({ status: 503, code: "session_labels_unsupported" });

    const validChildOnlyResponse = {
      sessions: [childOnlySession],
      ancestors: [rootContextWithKey],
      label_catalog_revision: "c4",
      page: { has_more: false, limit: 50, unit: "thread" },
    };
    mockJsonResponse(validChildOnlyResponse);
    await expect(
      fetchSessionCatalogPage({
        label_catalog_revision: "c4",
        label_view: "threads",
        label_sort_group: "lg-prio",
        sort: "label",
        include_ancestors: true,
        q: "child-hit",
      })
    ).resolves.toEqual(validChildOnlyResponse);

    // Rows view (Board without columnGroup) with sort=label does not require unit="thread".
    const boardRowsResponse = {
      sessions: [rootContextWithKey],
      label_catalog_revision: "c4",
      page: { has_more: false, limit: 50 },
    };
    mockJsonResponse(boardRowsResponse);
    await expect(
      fetchSessionCatalogPage({
        label_catalog_revision: "c4",
        label_view: "rows",
        label_sort_group: "lg-prio",
        sort: "label",
      })
    ).resolves.toEqual(boardRowsResponse);

    // Compliant response passes cleanly (including after reconnect/upgrade).
    const compliant = {
      sessions: [
        {
          ...mockSession,
          label_root_id: mockSession.id,
          label_sort_key: {
            value_id: "ll-urgent",
            position: 0,
            archived: false,
            root_id: mockSession.id,
            created_at: mockSession.created_at,
          },
        },
      ],
      label_catalog_revision: "c4",
      label_buckets: [
        { label_id: "ll-urgent", total: 1 },
        {
          label_id: "ll-archived",
          total: 2,
          archived_label: {
            id: "ll-archived",
            name: "Legacy",
            name_key: "legacy",
            color: "#6B7280",
            group_id: "lg-prio",
            position: 9,
            archived: true,
          },
        },
        { label_id: null, total: 0 },
      ],
      page: { has_more: false, limit: 50, unit: "thread" },
    };
    mockJsonResponse(compliant);
    await expect(
      fetchSessionCatalogPage({
        label_catalog_revision: "c4",
        label_view: "threads",
        label_group_by: "lg-prio",
        label_sort_group: "lg-prio",
        sort: "label",
      })
    ).resolves.toEqual(compliant);

    // Grouped page & facets reject missing explicit null bucket, duplicate IDs, unsafe totals, and invalid archived_label.
    const invalidBucketLists = [
      [{ label_id: "ll-urgent", total: 1 }],
      [
        { label_id: "ll-urgent", total: 1 },
        { label_id: "ll-urgent", total: 0 },
        { label_id: null, total: 0 },
      ],
      [
        { label_id: null, total: 0 },
        { label_id: null, total: 1 },
      ],
      [
        { label_id: "ll-urgent", total: -1 },
        { label_id: null, total: 0 },
      ],
      [
        { label_id: "ll-urgent", total: 1.5 },
        { label_id: null, total: 0 },
      ],
      [
        {
          label_id: "ll-archived",
          total: 1,
          archived_label: { id: "wrong-id", name: "Legacy", archived: true },
        },
        { label_id: null, total: 0 },
      ],
    ];
    for (const badBuckets of invalidBucketLists) {
      mockJsonResponse({
        sessions: [
          {
            ...mockSession,
            label_root_id: mockSession.id,
          },
        ],
        label_catalog_revision: "c4",
        label_buckets: badBuckets,
        page: { has_more: false, limit: 50, unit: "thread" },
      });
      await expect(
        fetchSessionCatalogPage({
          label_catalog_revision: "c4",
          label_view: "threads",
          label_group_by: "lg-prio",
        })
      ).rejects.toMatchObject({ status: 503, code: "session_labels_unsupported" });

      mockJsonResponse({
        label_catalog_revision: "c4",
        label_buckets: badBuckets,
        facets: {
          all: 1,
          needs_you: 0,
          working: 0,
          idle: 1,
          finished: 0,
          instances_needing_attention: 0,
          terminal_approvals: 0,
          board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 1 },
        },
        by_workspace: [],
        by_profile: [],
      });
      await expect(
        fetchSessionFacets({ label_catalog_revision: "c4", label_group_by: "lg-prio" })
      ).rejects.toMatchObject({ status: 503, code: "session_labels_unsupported" });
    }

    // Catalog-aware boundary validation verifies all expected active IDs while preserving archived buckets and missing-axis sources.
    const catalog = {
      labels: [
        {
          id: "ll-high",
          group_id: "lg-prio",
          name: "High",
          name_key: "high",
          color: "#EF4444",
          position: 0,
          archived: false,
        },
        {
          id: "ll-low",
          group_id: "lg-prio",
          name: "Low",
          name_key: "low",
          color: "#3B82F6",
          position: 1,
          archived: false,
        },
        {
          id: "ll-other-group",
          group_id: "lg-area",
          name: "Web",
          name_key: "web",
          color: "#10B981",
          position: 0,
          archived: false,
        },
      ],
    };
    expect(expectedActiveGroupLabelIds(catalog, "lg-prio")).toEqual(["ll-high", "ll-low"]);
    expect(
      validateSourceGroupedBuckets(
        [
          { label_id: "ll-low", total: 1 },
          { label_id: null, total: 0 },
        ],
        catalog,
        "lg-prio"
      )
    ).toMatchObject({ status: 503, code: "session_labels_unsupported" });
    expect(
      validateSourceGroupedBuckets(
        [
          { label_id: "ll-high", total: 0 },
          { label_id: "ll-low", total: 1 },
          {
            label_id: "ll-arch",
            total: 2,
            archived_label: {
              id: "ll-arch",
              name: "Old",
              name_key: "old",
              color: "#6B7280",
              group_id: "lg-prio",
              position: 2,
              archived: true,
            },
          },
          { label_id: null, total: 0 },
        ],
        catalog,
        "lg-prio"
      )
    ).toBeNull();
    expect(validateSourceGroupedBuckets(undefined, catalog, null)).toBeNull();

    // Grouped head page validation enforces active IDs when axis exists and real nonnegative page.total when missing.
    expect(
      validateSourceGroupedHeadPage({
        query: { label_group_by: "lg-prio", label_catalog_revision: "c2", label_view: "threads" },
        page: {
          sessions: [],
          label_catalog_revision: "c2",
          label_buckets: [
            { label_id: "ll-low", total: 1 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 1, unit: "thread" },
        },
        source: catalog,
        sourceGroupId: "lg-prio",
        missingGroupingAxis: false,
      })
    ).toMatchObject({ status: 503, code: "session_labels_unsupported" });
    expect(
      validateSourceGroupedHeadPage({
        query: { label_catalog_revision: "c2", label_view: "threads", skip_total: false },
        page: {
          sessions: [],
          label_catalog_revision: "c2",
          page: { has_more: false, limit: 1, unit: "thread" },
        },
        source: { labels: [] },
        sourceGroupId: null,
        missingGroupingAxis: true,
      })
    ).toMatchObject({ status: 503, code: "session_labels_unsupported" });
    expect(
      validateSourceGroupedHeadPage({
        query: { label_catalog_revision: "c2", label_view: "threads", skip_total: false },
        page: {
          sessions: [],
          label_catalog_revision: "c2",
          page: { has_more: false, limit: 1, total: 0, unit: "thread" },
        },
        source: { labels: [] },
        sourceGroupId: null,
        missingGroupingAxis: true,
      })
    ).toBeNull();
  });
});

describe("fetchSessionCommands", () => {
  it("reads the normalized workspace-fenced command catalog", async () => {
    const response = { commands: [], revision: "revision-1" };
    mockJsonResponse(response);

    await expect(fetchSessionCommands(" ws_alpha ", " sess-001 ")).resolves.toEqual(response);

    await expectFetchRequest({
      path: "/api/workspaces/ws_alpha/sessions/sess-001/commands",
    });
  });
});

describe("invokeSessionCommand", () => {
  it("posts the command arguments and returns the accepted receipt", async () => {
    const receipt = {
      session_id: "sess-001",
      turn_id: "turn-9",
      kind: "agent_command",
      resolved_command: "compact",
      advertised: false,
      status: "accepted",
    };
    mockJsonResponse(receipt, { status: 202 });

    await expect(
      invokeSessionCommand(" ws_alpha ", " sess-001 ", "compress", {
        args: "keep decisions",
        allow_unadvertised: true,
        expected_catalog_revision: "rev-7",
      })
    ).resolves.toEqual(receipt);

    await expectFetchRequest({
      body: {
        args: "keep decisions",
        allow_unadvertised: true,
        expected_catalog_revision: "rev-7",
      },
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/commands/compress/invoke",
    });
  });

  it("throws the daemon refusal with its code", async () => {
    mockJsonResponse(
      { error: "command is not advertised", code: "command_not_advertised" },
      { status: 409 }
    );

    await expect(invokeSessionCommand("ws_alpha", "sess-001", "deploy", {})).rejects.toMatchObject({
      code: "command_not_advertised",
      status: 409,
    });
  });
});

it("reads a remote session from its computer and keeps the same local identifiers in a separate cache", async () => {
  const client = new QueryClient();
  const id = mockSession.id;
  const workspace = WORKSPACE_ID;
  const path = `/api/workspaces/${workspace}/sessions/${id}/`;
  const reads: readonly [string, object, (computerId: ComputerId) => Promise<unknown>][] = [
    [
      "goal",
      { goal: null },
      computerId => client.fetchQuery(sessionGoalOptions(workspace, id, computerId)),
    ],
    [
      "clarifications",
      { clarifications: [] },
      computerId =>
        client.fetchQuery(sessionClarificationsOptions(workspace, id, true, computerId)),
    ],
    [
      "commands",
      { commands: [], revision: "one" },
      computerId => client.fetchQuery(sessionCommandsOptions(workspace, id, true, computerId)),
    ],
    [
      "links?all_profiles=true",
      { items: [] },
      computerId => client.fetchQuery(sessionLinkedWorkOptions(workspace, id, computerId)),
    ],
    [
      "prompt/queue",
      { inputs: [] },
      computerId => client.fetchQuery(sessionInputsOptions(workspace, id, { computerId })),
    ],
    [
      "sides",
      { sides: [] },
      computerId => client.fetchQuery(sessionSidesOptions(workspace, id, { computerId })),
    ],
    [
      "usage",
      { usage: sessionContextUsageFixture },
      computerId => client.fetchQuery(sessionUsageOptions(workspace, id, undefined, computerId)),
    ],
    [
      "usage/turns",
      sessionContextTurnsFixture,
      computerId =>
        client.fetchQuery(sessionUsageTurnsOptions(workspace, id, undefined, computerId)),
    ],
  ];
  try {
    for (const [index, [suffix, response, fetchQuery]] of reads.entries()) {
      mockJsonResponse(response);
      await fetchQuery("cmp_target");
      await expectFetchRequest({ path: "/c/cmp_target" + path + suffix, callIndex: index * 2 });
      mockJsonResponse(response);
      await fetchQuery("local");
      await expectFetchRequest({ path: path + suffix, callIndex: index * 2 + 1 });
    }
    expect(client.getQueryCache().findAll({ queryKey: ["computer", "cmp_target"] })).toHaveLength(
      reads.length
    );
    expect(client.getQueryCache().findAll({ queryKey: ["computer", "local"] })).toHaveLength(
      reads.length
    );
  } finally {
    client.clear();
  }
});

describe("mutateSessionGoal", () => {
  it("sends the structured Goal operation to the session route", async () => {
    const response = {
      outcome: "paused",
      reason_code: null,
      replaced_run_id: null,
      snapshot: null,
    };
    mockJsonResponse(response);

    await expect(
      mutateSessionGoal("ws_alpha", "sess-001", { operation: "pause" })
    ).resolves.toEqual(response);

    await expectFetchRequest({
      body: { operation: "pause" },
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/goal",
    });
  });
});

describe("buildSessionStreamUrl", () => {
  it("uses the cache fence for reconnects without the removed replay parameter", () => {
    const url = new URL(
      buildSessionStreamUrl(WORKSPACE_ID, "sess-001", {
        afterSequence: 18,
        epoch: 3,
        generation: 7,
      }),
      "http://localhost"
    );

    expect(url.searchParams.get("frames")).toBe("transcript");
    expect(url.searchParams.get("tool_images")).toBe("reference");
    expect(url.searchParams.get("parts_patch")).toBe("true");
    expect(url.searchParams.get("after_sequence")).toBe("18");
    expect(url.searchParams.get("epoch")).toBe("3");
    expect(url.searchParams.get("generation")).toBe("7");
    expect(url.searchParams.has("replay")).toBe(false);
  });
});

describe("createSession", () => {
  it("sends correct POST body with agent_name", async () => {
    mockJsonResponse({ session: mockSession });

    const result = await createSession({ agent_name: "claude-agent" });

    expect(result).toEqual(mockSession);
    await expectFetchRequest({
      body: { agent_name: "claude-agent" },
      method: "POST",
      path: "/api/sessions",
    });
  });

  it("allows create session without agent_name", async () => {
    mockJsonResponse({ session: mockSession });

    await createSession({});

    await expectFetchRequest({
      body: {},
      method: "POST",
      path: "/api/sessions",
    });
  });

  it("sends optional name and workspace", async () => {
    mockJsonResponse({ session: mockSession });

    await createSession({
      agent_name: "claude-agent",
      name: "My Session",
      workspace: "/home",
    });

    await expectFetchRequest({
      body: {
        agent_name: "claude-agent",
        name: "My Session",
        workspace: "/home",
      },
      method: "POST",
      path: "/api/sessions",
    });
  });

  it("preserves parent session provenance when creating a recovery fork", async () => {
    mockJsonResponse({ session: mockSession });

    await createSession({
      agent_name: "codex-agent",
      parent_session_id: "sess-dead",
      workspace: "ws_alpha",
    });

    await expectFetchRequest({
      body: {
        agent_name: "codex-agent",
        parent_session_id: "sess-dead",
        workspace: "ws_alpha",
      },
      method: "POST",
      path: "/api/sessions",
    });
  });

  it("sends workspace_path when creating from an explicit path", async () => {
    mockJsonResponse({ session: mockSession });

    await createSession({
      agent_name: "claude-agent",
      workspace_path: "/workspace/demo",
    });

    await expectFetchRequest({
      body: {
        agent_name: "claude-agent",
        workspace_path: "/workspace/demo",
      },
      method: "POST",
      path: "/api/sessions",
    });
  });

  it("throws 'Max sessions reached' on 409", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(new Response(null, { status: 409 }));

    await expect(createSession({ agent_name: "claude-agent" })).rejects.toThrow(
      "Max sessions reached"
    );
  });

  it("preserves structured 409 error codes such as local_execution_disabled", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(
      new Response(
        JSON.stringify({
          code: "local_execution_disabled",
          error: "Running agents on this computer is turned off.",
        }),
        { status: 409, headers: { "Content-Type": "application/json" } }
      )
    );

    await expect(createSession({ agent_name: "claude-agent" })).rejects.toMatchObject({
      status: 409,
      code: "local_execution_disabled",
      message: "Running agents on this computer is turned off.",
    });
  });

  it("preserves placed computer_id returned when creating a session with Auto", async () => {
    mockJsonResponse({ session: mockSession, computer_id: "cmp_studio" }, { status: 201 });

    const result = await createSession({
      agent_name: "claude-agent",
      computer: "auto",
      workspace: WORKSPACE_ID,
    });

    expect(result).toEqual({ ...mockSession, computer_id: "cmp_studio" });
  });

  it("throws generic error for other failures", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(new Response(null, { status: 500 }));

    await expect(createSession({ agent_name: "claude-agent" })).rejects.toThrow(
      "Failed to create session: 500"
    );
  });
});

describe("deleteSessionSide", () => {
  it.each([
    ["post_commit_cleanup", ["sess-side", "sess-sub-1"], "sess-sub-2"],
    ["rolled_back", [], "sess-side"],
    ["rollback_failed", [], "sess-side"],
  ] as const)(
    "decodes a %s `session_delete_partial` into its typed disposition",
    async (phase, deletedIds, failedId) => {
      mockJsonResponse(
        {
          code: "session_delete_partial",
          message: "cleanup of sess-sub-2 failed",
          phase,
          deleted_ids: deletedIds,
          failed_id: failedId,
        },
        { status: 500 }
      );

      const error = await deleteSessionSide(WORKSPACE_ID, "sess-main", "sess-side", {
        expectedFamilyRevision: "family-1",
      }).catch((caught: unknown) => caught);

      expect(error).toBeInstanceOf(SessionSideDeletePartialError);
      expect(error).toMatchObject({
        status: 500,
        code: "session_delete_partial",
        message: "cleanup of sess-sub-2 failed",
        phase,
        deletedIds,
        failedId,
      });
    }
  );
});

describe("fetchSession", () => {
  it("returns single SessionPayload on success", async () => {
    mockJsonResponse({ session: mockSession });

    const result = await fetchSession(WORKSPACE_ID, "sess-001");

    expect(result).toEqual(mockSession);
    await expectFetchRequest({
      path: "/api/workspaces/ws_alpha/sessions/sess-001?include_health=true&all_profiles=true",
    });
  });

  it.each([
    { status: 503, code: "daemon_starting", missing: false },
    { status: 404, code: null, missing: false },
    { status: 404, code: "route_not_found", missing: false },
    { status: 404, code: "session_not_found", missing: true },
  ])(
    "Should classify a remote session read with HTTP $status and code $code",
    async ({ status, code, missing }) => {
      if (code) mockJsonResponse({ code }, { status });
      else
        vi.mocked(globalThis.fetch).mockResolvedValue(
          new Response("404 page not found\n", { status })
        );

      const error: unknown = await fetchSession(WORKSPACE_ID, "one", undefined, "cmp_remote").catch(
        error => error
      );
      expect(error).toBeInstanceOf(SessionApiError);
      expect(error).toMatchObject({ status, code });
      expect(error instanceof SessionNotFoundError).toBe(missing);
      expect(isSessionUnavailable(error)).toBe(missing);
    }
  );

  it("throws 404 error for unknown session", async () => {
    mockJsonResponse({ error: "Session not found", code: "session_not_found" }, { status: 404 });

    await expect(fetchSession(WORKSPACE_ID, "unknown")).rejects.toThrow(
      "Session not found: unknown"
    );
  });

  it("encodes session id in URL", async () => {
    mockJsonResponse({ session: mockSession });

    await fetchSession(WORKSPACE_ID, "id with spaces");

    await expectFetchRequest({
      path: "/api/workspaces/ws_alpha/sessions/id%20with%20spaces?include_health=true&all_profiles=true",
    });
  });
});

describe("renameSession", () => {
  it("patches the workspace-scoped session name and returns the durable session", async () => {
    const renamed = { ...mockSession, name: "Release review" };
    mockJsonResponse({ session: renamed });
    const controller = new AbortController();

    await expect(
      renameSession(
        WORKSPACE_ID,
        "sess-001",
        "design",
        { name: "Release review" },
        controller.signal
      )
    ).resolves.toEqual(renamed);
    await expectFetchRequest({
      body: { name: "Release review" },
      method: "PATCH",
      path: "/api/workspaces/ws_alpha/sessions/sess-001?profile=design",
      signal: controller.signal,
    });
  });
});

describe("stopSession", () => {
  it("requests an asynchronous stop by default and resolves with the acceptance", async () => {
    const accepted = {
      escalated: false,
      session_id: "sess-001",
      state: "stopping",
      status: "stopping",
      stop_cause: "user_requested",
      verified: false,
    };
    mockJsonResponse(accepted, { status: 202 });
    const controller = new AbortController();

    await expect(
      stopSession(WORKSPACE_ID, "sess-001", "studio", { signal: controller.signal })
    ).resolves.toEqual(accepted);

    await expectFetchRequest({
      body: { wait: false },
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/stop?profile=studio",
      signal: controller.signal,
    });
  });

  // A retry of `stop_verification_failed` waits on the daemon's settled answer,
  // which is allowed to be unverified again: the adapter surfaces it as-is.
  it("waits for the settled outcome when asked and surfaces an unverified answer", async () => {
    const unverified = {
      attention: "stop_verification_failed",
      escalated: true,
      phase: "forced",
      session_id: "sess-001",
      state: "stopping",
      status: "stopping",
      stop_cause: "user_requested",
      stopped_after: "20s",
      verified: false,
    };
    mockJsonResponse(unverified);

    await expect(
      stopSession(WORKSPACE_ID, "sess-001", "studio", { wait: true, includeChildren: true })
    ).resolves.toEqual(unverified);

    await expectFetchRequest({
      body: { wait: true, include_children: true },
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/stop?profile=studio",
    });
  });

  it("resolves when the session is already stopped", async () => {
    const alreadyStopped = {
      escalated: false,
      session_id: "sess-001",
      state: "stopped",
      status: "already-stopped",
      verified: true,
    };
    mockJsonResponse(alreadyStopped);

    await expect(stopSession(WORKSPACE_ID, "sess-001", "studio")).resolves.toEqual(alreadyStopped);

    await expectFetchRequest({
      body: { wait: false },
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/stop?profile=studio",
    });
  });

  it("throws 404 error for unknown session", async () => {
    mockJsonResponse({ error: "Session not found", code: "session_not_found" }, { status: 404 });

    await expect(stopSession(WORKSPACE_ID, "unknown", "studio")).rejects.toThrow(
      "Session not found: unknown"
    );
  });

  it("throws generic error for other failures", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(new Response(null, { status: 500 }));

    await expect(stopSession(WORKSPACE_ID, "sess-001", "studio")).rejects.toThrow(
      'Failed to stop session "sess-001": 500'
    );
  });
});

describe("session runtime selection", () => {
  it("persists the complete selection with the current revision", async () => {
    mockJsonResponse({ session: mockSession });

    await setSessionRuntime(WORKSPACE_ID, "sess-001", {
      expected_revision: 4,
      runtime: {
        provider: "claude",
        model: "claude-fable-5",
        reasoning_effort: "max",
        speed: "fast",
      },
    });

    await expectFetchRequest({
      body: {
        expected_revision: 4,
        runtime: {
          provider: "claude",
          model: "claude-fable-5",
          reasoning_effort: "max",
          speed: "fast",
        },
      },
      method: "PUT",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/runtime",
    });
  });

  it.each([
    { profile: undefined, suffix: "" },
    { profile: "studio", suffix: "?profile=studio" },
  ])("routes an empty workspace id to @user with profile $profile", async ({ profile, suffix }) => {
    mockJsonResponse({ session: mockSession });

    await setSessionRuntime(
      "",
      "sess-user-001",
      { expected_revision: 0, runtime: { provider: "claude", model: "claude-sonnet-5-5" } },
      undefined,
      undefined,
      profile
    );

    await expectFetchRequest({
      body: {
        expected_revision: 0,
        runtime: { provider: "claude", model: "claude-sonnet-5-5" },
      },
      method: "PUT",
      path: `/api/workspaces/%40user/sessions/sess-user-001/runtime${suffix}`,
    });
  });

  it("clears the selection with an explicit revision fence", async () => {
    mockJsonResponse({ session: mockSession });

    await clearSessionRuntime(WORKSPACE_ID, "sess-001", 5);

    const request = await fetchRequest();
    const url = new URL(request.url);
    expect(request.method).toBe("DELETE");
    expect(url.pathname).toBe("/api/workspaces/ws_alpha/sessions/sess-001/runtime");
    expect(url.searchParams.get("expected_revision")).toBe("5");
  });
});

describe("deleteSession", () => {
  it("calls DELETE endpoint", async () => {
    mockEmptyResponse();

    await deleteSession(WORKSPACE_ID, "sess-001", "work");

    await expectFetchRequest({
      method: "DELETE",
      path: "/api/workspaces/ws_alpha/sessions/sess-001?profile=work",
    });
  });

  it("throws 404 error for unknown session", async () => {
    mockJsonResponse({ error: "Session not found", code: "session_not_found" }, { status: 404 });

    await expect(deleteSession(WORKSPACE_ID, "unknown", "work")).rejects.toThrow(
      "Session not found: unknown"
    );
  });

  it("throws generic error for other failures", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(new Response(null, { status: 500 }));

    await expect(deleteSession(WORKSPACE_ID, "sess-001", "work")).rejects.toThrow(
      'Failed to delete session "sess-001": 500'
    );
  });
});

describe("session archive", () => {
  it("archives a stopped session through its workspace endpoint", async () => {
    const archivedSession = { ...mockSession, archived_at: "2026-08-04T12:00:00Z" };
    mockJsonResponse({ session: archivedSession });

    await expect(archiveSession(WORKSPACE_ID, mockSession.id, "design")).resolves.toEqual(
      archivedSession
    );
    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/archive?profile=design",
    });
  });

  it("asks the daemon to stop a live session before archiving it", async () => {
    const archivedSession = {
      ...mockSession,
      state: "stopped",
      archived_at: "2026-08-04T12:00:00Z",
    };
    mockJsonResponse({ session: archivedSession });

    await expect(
      archiveSession(WORKSPACE_ID, mockSession.id, "design", undefined, true)
    ).resolves.toEqual(archivedSession);
    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/archive?profile=design&stop=true",
    });
  });

  it("restores an archived session through its workspace endpoint", async () => {
    const restoredSession = { ...mockSession, archived_at: null };
    mockJsonResponse({ session: restoredSession });

    await expect(unarchiveSession(WORKSPACE_ID, mockSession.id, "design")).resolves.toEqual(
      restoredSession
    );
    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/unarchive?profile=design",
    });
  });
});

describe("session Later", () => {
  it("parks a session with its reason and return date through its workspace endpoint", async () => {
    const parked = {
      ...mockSession,
      state: "stopped",
      later: { parked_at: "2026-08-04T12:00:00Z", reason: "Vendor", pending_messages: 0 },
    };
    mockJsonResponse({ session: parked });

    await expect(
      moveSessionToLater(WORKSPACE_ID, mockSession.id, "design", {
        reason: "Vendor",
        return_at: "2026-08-10T09:00:00Z",
      })
    ).resolves.toEqual(parked);
    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/later?profile=design",
      body: { reason: "Vendor", return_at: "2026-08-10T09:00:00Z" },
    });
  });

  it("carries the daemon's refusal code when a subagent cannot move on its own", async () => {
    mockJsonResponse(
      { code: "subagent_later_follows_parent", error: "subagents move with their parent" },
      { status: 409 }
    );
    const error = await moveSessionToLater(WORKSPACE_ID, "sess-001", "design", {}).catch(
      (reason: unknown) => reason
    );
    expect(error).toBeInstanceOf(SessionApiError);
    expect(error).toMatchObject({ code: "subagent_later_follows_parent", status: 409 });
  });

  it("brings a parked session back through its workspace endpoint", async () => {
    const back = { ...mockSession, later: null };
    mockJsonResponse({ session: back });

    await expect(resumeSessionFromLater(WORKSPACE_ID, mockSession.id, "design")).resolves.toEqual(
      back
    );
    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/resume-later?profile=design",
      body: {},
    });
  });

  it("marks a session's Needs you as seen through its workspace endpoint", async () => {
    const seen = { ...mockSession, attention_dismissible: false };
    mockJsonResponse({ session: seen });

    await expect(markSessionSeen(WORKSPACE_ID, mockSession.id, "design")).resolves.toEqual(seen);
    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/mark-seen?profile=design",
      body: { acknowledge_blockers: true },
    });
  });

  it("Should acknowledge all descendants with one profile-scoped request", async () => {
    const result = {
      dry_run: false,
      matched: 101,
      marked: 101,
      acknowledged: 3,
      unchanged: 0,
      skipped: 0,
      skip_counts: {},
      failures: [],
    };
    mockJsonResponse(result);
    await expect(markSessionsSeen({ root_session_id: "root" }, "design")).resolves.toEqual(result);
    await expectFetchRequest({
      method: "POST",
      path: "/api/sessions/mark-seen?profile=design",
      body: { root_session_id: "root", acknowledge_blockers: true },
    });
  });

  it("carries the daemon's refusal code when the session still waits on an answer", async () => {
    mockJsonResponse(
      {
        code: "attention_requires_action",
        error: "session sess-001 needs you to answer its question",
      },
      { status: 409 }
    );
    const error = await markSessionSeen(WORKSPACE_ID, "sess-001", "design").catch(
      (reason: unknown) => reason
    );
    expect(error).toBeInstanceOf(SessionApiError);
    expect(error).toMatchObject({ code: "attention_requires_action", status: 409 });
  });
});

describe("markSessionNoticeSeen", () => {
  const notice = { workspaceId: WORKSPACE_ID, sessionId: "sess-001", noticeId: "card:arpt-1:2" };

  it("Should send the ID of one notice through the session endpoint", async () => {
    mockEmptyResponse({ status: 204 });
    await expect(markSessionNoticeSeen(notice)).resolves.toBe("sent");
    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/notices/seen",
      body: { notice_id: "card:arpt-1:2" },
    });
  });

  it.each([
    { status: 404, body: { code: "route_not_found", error: "No route" }, result: "unsupported" },
    { status: 404, body: { code: "route_not_remote", error: "No route" }, result: "unsupported" },
    { status: 404, body: {}, result: "unsupported" },
    { status: 405, body: {}, result: "unsupported" },
    { status: 403, body: { code: "person_only", error: "Refused" }, result: "unsupported" },
    { status: 404, body: { code: "session_not_found", error: "Gone" }, result: "refused" },
    { status: 503, body: { error: "Unavailable" }, result: "refused" },
  ])("Should read $status $body.code as $result", async ({ status, body, result }) => {
    mockJsonResponse(body, { status });
    await expect(markSessionNoticeSeen(notice)).resolves.toBe(result);
  });
});

describe("compactSession", () => {
  const receipt = {
    command: "compact",
    prompt_id: "prompt-compact-1",
    session_id: "sess-001",
    status: "accepted",
  };

  it("posts an empty body to the compact route and resolves with the 202 receipt", async () => {
    mockJsonResponse(receipt, { status: 202 });
    const controller = new AbortController();

    await expect(compactSession(WORKSPACE_ID, "sess-001", controller.signal)).resolves.toEqual(
      receipt
    );

    await expectFetchRequest({
      body: {},
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/compact",
      signal: controller.signal,
    });
  });

  it.each(["session_busy", "compaction_unsupported"])(
    "carries the %s code and the daemon message on a 409",
    async code => {
      mockJsonResponse({ code, error: `daemon says ${code}` }, { status: 409 });

      const error = await compactSession(WORKSPACE_ID, "sess-001").catch(
        (reason: unknown) => reason
      );

      expect(error).toBeInstanceOf(SessionApiError);
      expect(error).toMatchObject({
        code,
        message: `daemon says ${code}`,
        sessionId: "sess-001",
        status: 409,
      });
    }
  );

  it("reports an unknown session as not found", async () => {
    mockJsonResponse({ error: "Session not found", code: "session_not_found" }, { status: 404 });

    await expect(compactSession(WORKSPACE_ID, "unknown")).rejects.toBeInstanceOf(
      SessionNotFoundError
    );
  });
});

describe("cancelSessionPrompt", () => {
  it("calls POST prompt cancel endpoint", async () => {
    mockEmptyResponse();

    // A daemon that sent no body leaves the verdict unknown, never invented.
    await expect(cancelSessionPrompt(WORKSPACE_ID, "sess-001")).resolves.toBeNull();

    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/prompt/cancel",
    });
  });

  it("returns the daemon's cancel verdict from the 200 body", async () => {
    mockJsonResponse({ outcome: "nothing-in-flight", session_id: "sess-001" });

    await expect(cancelSessionPrompt(WORKSPACE_ID, "sess-001")).resolves.toEqual({
      outcome: "nothing-in-flight",
      session_id: "sess-001",
    });
  });

  it("throws 404 error for unknown session", async () => {
    mockJsonResponse({ error: "Session not found", code: "session_not_found" }, { status: 404 });

    await expect(cancelSessionPrompt(WORKSPACE_ID, "unknown")).rejects.toThrow(
      "Session not found: unknown"
    );
  });

  it("Should keep plain 404 responses distinct from missing sessions on direct requests", async () => {
    vi.mocked(globalThis.fetch).mockImplementation(
      async () => new Response("404 page not found", { status: 404 })
    );
    for (const request of [cancelSessionPrompt, clearSessionConversation]) {
      await expect(request(WORKSPACE_ID, "one")).rejects.toMatchObject({ status: 404, code: null });
    }
  });

  it("passes abort signal to fetch", async () => {
    mockEmptyResponse();

    const controller = new AbortController();
    await cancelSessionPrompt(WORKSPACE_ID, "sess-001", controller.signal);

    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/prompt/cancel",
      signal: controller.signal,
    });
  });
});

describe("sendSessionPrompt", () => {
  it.each(["goal_replace_required", "goal_replace_stale"])(
    "preserves the typed %s rejection for the replacement action",
    async reason => {
      const goal = {
        outcome: "error",
        reason_code: reason,
        replaced_run_id: null,
        snapshot: { run_id: "run-current", objective: "Keep current work" },
      };
      mockJsonResponse({ prompt: { status: "goal", goal } }, { status: 409 });

      const error = await sendSessionPrompt(WORKSPACE_ID, "sess-001", {
        idempotency_key: "idempotency-001",
        message_id: "message-001",
        messages: [
          {
            id: "message-001",
            role: "user",
            parts: [{ type: "text", text: "/goal New objective" }],
          },
        ],
        mode: "steer",
      }).catch(error => error);

      expect(error).toBeInstanceOf(SessionGoalCommandError);
      expect(error).toMatchObject({ status: 409, sessionId: "sess-001", result: goal });
    }
  );

  it("unwraps the Goal result from the durable prompt envelope", async () => {
    const goalResult = {
      outcome: "cleared" as const,
      reason_code: null,
      replaced_run_id: null,
      snapshot: null,
    };
    mockJsonResponse({ prompt: { goal: goalResult, status: "accepted" } });

    const result = await sendSessionPrompt(WORKSPACE_ID, "sess-001", {
      idempotency_key: "idempotency-001",
      message_id: "message-001",
      messages: [
        {
          id: "message-001",
          parts: [{ text: "/goal clear", type: "text" }],
          role: "user",
        },
      ],
    });

    expect(result).toEqual(goalResult);
    await expectFetchRequest({
      body: {
        idempotency_key: "idempotency-001",
        message_id: "message-001",
        messages: [
          {
            id: "message-001",
            parts: [{ text: "/goal clear", type: "text" }],
            role: "user",
          },
        ],
      },
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/prompt",
    });
  });
});

describe("sendSessionPrompt busy-send answers", () => {
  const request = {
    idempotency_key: "idempotency-002",
    message_id: "message-002",
    messages: [
      {
        id: "message-002",
        parts: [{ text: "Focus on the failing test.", type: "text" }],
        role: "user" as const,
      },
    ],
    mode: "steer" as const,
  };

  it("returns the disposition envelope for a busy send", async () => {
    mockJsonResponse(
      {
        prompt: {
          delivery: "direct",
          disposition: "steering",
          idempotency_key: "idempotency-002",
          message_id: "message-002",
          queue_position: 0,
          replayed: false,
          status: "steering",
          steer_delivery: "injected",
          turn_id: "turn-001",
        },
      },
      { status: 202 }
    );

    const result = await sendSessionPrompt(WORKSPACE_ID, "sess-001", request);

    expect(result).toMatchObject({ disposition: "steering", steer_delivery: "injected" });
    await expectFetchRequest({
      body: request,
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/prompt",
    });
  });

  it("releases a direct-turn event stream and reports the turn as direct", async () => {
    // The turn ended before admission: the daemon started a direct turn and
    // streamed it. The stream must be released, never awaited to completion.
    const cancel = vi.fn(() => Promise.resolve());
    const body = new ReadableStream<Uint8Array>({
      cancel,
      start() {
        // Never closes on its own — a live prompt stream.
      },
    });
    vi.mocked(globalThis.fetch).mockResolvedValue(
      new Response(body, {
        headers: { "Content-Type": "text/event-stream", "x-vercel-ai-ui-message-stream": "v1" },
        status: 200,
      })
    );

    const result = await sendSessionPrompt(WORKSPACE_ID, "sess-001", request);

    expect(result).toEqual({
      direct_turn: true,
      idempotency_key: "idempotency-002",
      message_id: "message-002",
    });
    expect(cancel).toHaveBeenCalledOnce();
  });

  it("carries the daemon's refusal code and current turn on the typed error", async () => {
    mockJsonResponse(
      {
        code: "active_turn_mismatch",
        current_turn_id: "turn-002",
        error: "session: active turn mismatch: expected turn-001, active turn-002",
      },
      { status: 409 }
    );

    await expect(sendSessionPrompt(WORKSPACE_ID, "sess-001", request)).rejects.toMatchObject({
      code: "active_turn_mismatch",
      currentTurnId: "turn-002",
      name: "SessionApiError",
      status: 409,
    });
  });
});

describe("rewindSession", () => {
  it("sends the durable message identity and transcript fence, then returns the draft", async () => {
    mockJsonResponse({
      rewind: { draft_text: "Use the earlier plan instead." },
      session: mockSession,
    });
    const controller = new AbortController();

    const result = await rewindSession(
      WORKSPACE_ID,
      "sess-001",
      "design",
      {
        expected_epoch: 3,
        expected_generation: 7,
        expected_max_sequence: 19,
        idempotency_key: "rewind-idempotency-001",
        message_id: "message-001",
      },
      controller.signal
    );

    expect(result).toEqual({
      rewind: { draft_text: "Use the earlier plan instead." },
      session: mockSession,
    });
    await expectFetchRequest({
      body: {
        expected_epoch: 3,
        expected_generation: 7,
        expected_max_sequence: 19,
        idempotency_key: "rewind-idempotency-001",
        message_id: "message-001",
      },
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/rewind?profile=design",
      signal: controller.signal,
    });
  });

  it("distinguishes 404 session_not_found from 404 rewind_target_not_found and decodes details.rolled_back", async () => {
    mockJsonResponse(
      { error: "Checkpoint message not found in this session.", code: "rewind_target_not_found" },
      { status: 404 }
    );
    const targetErr = await rewindSession(
      WORKSPACE_ID,
      "sess-001",
      "design",
      {
        expected_epoch: 1,
        expected_generation: 1,
        expected_max_sequence: 5,
        idempotency_key: "k-1",
        message_id: "missing-msg",
      },
      new AbortController().signal
    ).catch((err: unknown) => err);
    expect(targetErr).toBeInstanceOf(SessionApiError);
    expect(targetErr).not.toBeInstanceOf(SessionNotFoundError);
    expect((targetErr as SessionApiError).code).toBe("rewind_target_not_found");
    expect(isAuthoritativeRewindRefusal(targetErr)).toBe(true);

    mockJsonResponse({ error: "Session not found.", code: "session_not_found" }, { status: 404 });
    await expect(
      rewindSession(
        WORKSPACE_ID,
        "sess-missing",
        "design",
        {
          expected_epoch: 1,
          expected_generation: 1,
          expected_max_sequence: 5,
          idempotency_key: "k-2",
          message_id: "msg-1",
        },
        new AbortController().signal
      )
    ).rejects.toBeInstanceOf(SessionNotFoundError);

    mockJsonResponse(
      {
        error: "Could not restore workspace files.",
        code: "rewind_file_restore_failed",
        details: { rolled_back: "true" },
      },
      { status: 500 }
    );
    const rolledBackErr = await rewindSession(
      WORKSPACE_ID,
      "sess-001",
      "design",
      {
        expected_epoch: 1,
        expected_generation: 1,
        expected_max_sequence: 5,
        idempotency_key: "k-3",
        message_id: "msg-1",
        restore_files: true,
        expected_restore_plan_digest: "sha256:abc",
      },
      new AbortController().signal
    ).catch((err: unknown) => err);
    expect(rolledBackErr).toBeInstanceOf(SessionApiError);
    expect((rolledBackErr as SessionApiError).details?.rolled_back).toBe("true");
    expect(isAuthoritativeRewindRefusal(rolledBackErr)).toBe(true);
    expect(
      isAuthoritativeRewindRefusal(
        new SessionApiError("failed", 500, "sess-001", {
          code: "rewind_file_restore_failed",
          details: { rolled_back: "false" },
        })
      )
    ).toBe(false);
    expect(
      isAuthoritativeRewindRefusal(
        new SessionApiError("timeout", 408, "sess-001", { code: "rewind_plan_changed" })
      )
    ).toBe(false);
    // CR-003 / CR-005: 5xx carrying any normally allowlisted code (including rewind_recovery_incomplete)
    // is ambiguous and must NOT unlock a locked rewind attempt.
    expect(
      isAuthoritativeRewindRefusal(
        new SessionApiError("service unavailable", 503, "sess-001", {
          code: "rewind_fence_conflict",
        })
      )
    ).toBe(false);
    expect(
      isAuthoritativeRewindRefusal(
        new SessionApiError("uncertain recovery", 500, "sess-001", {
          code: "rewind_recovery_incomplete",
        })
      )
    ).toBe(false);
    expect(
      isAuthoritativeRewindRefusal(
        new SessionApiError("outcome unknown", 503, "sess-001", {
          code: "rewind_outcome_unknown",
          details: { retryable: "true" },
        })
      )
    ).toBe(false);
    expect(
      isAuthoritativeRewindRefusal(
        new SessionApiError("preflight recovery block", 409, "sess-001", {
          code: "rewind_recovery_incomplete",
        })
      )
    ).toBe(true);
    expect(
      isAuthoritativeRewindRefusal(
        new SessionApiError("scope required", 403, "sess-001", {
          code: "remote_scope_required",
        })
      )
    ).toBe(true);
    expect(
      isAuthoritativeRewindRefusal(
        new SessionApiError("recovery changed", 409, "sess-001", {
          code: "rewind_recovery_changed",
        })
      )
    ).toBe(true);
    expect(
      isAuthoritativeRewindRefusal(
        new SessionApiError("recovery changed server error", 500, "sess-001", {
          code: "rewind_recovery_changed",
        })
      )
    ).toBe(false);
    expect(isAuthoritativeRewindRefusal(new SessionApiError("404 page not found", 404))).toBe(
      false
    );
    // 404 session_not_found is terminal on fresh submit, but stays conservative on retry of an
    // already-locked ambiguous attempt because 404 alone does not prove earlier non-commit.
    expect(isAuthoritativeRewindRefusal(new SessionNotFoundError("sess-001"))).toBe(true);
    expect(
      isAuthoritativeRewindRefusal(new SessionNotFoundError("sess-001"), {
        hasLockedAttempt: false,
      })
    ).toBe(true);
    expect(
      isAuthoritativeRewindRefusal(new SessionNotFoundError("sess-001"), {
        hasLockedAttempt: true,
      })
    ).toBe(false);
  });

  it("lists checkpoints with server search, previews rewind with files_cursor, and recovers checkout", async () => {
    mockJsonResponse({
      session_id: "sess-001",
      transcript_epoch: 2,
      generation: 9,
      max_sequence: 80,
      rewind_eligible: true,
      rewind_ineligible_reason: "",
      file_restore_supported: true,
      file_restore_eligible: true,
      file_restore_ineligible_reason: "",
      has_hidden_conflicts: false,
      conflicting_sessions: [],
      checkpoints: [],
      next_cursor: "cur-2",
    });
    const list = await listSessionCheckpoints(WORKSPACE_ID, "sess-001", {
      q: "auth",
      limit: 25,
      cursor: "cur-1",
    });
    expect(list.next_cursor).toBe("cur-2");
    await expectFetchRequest({
      callIndex: 0,
      method: "GET",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/checkpoints?q=auth&limit=25&cursor=cur-1",
    });

    mockJsonResponse({
      target_message_id: "msg-1",
      target_prompt_preview: "Auth fix",
      target_attachment_count: 0,
      transcript_epoch: 2,
      generation: 9,
      max_sequence: 80,
      discarded_turns: 2,
      discarded_messages: 4,
      active_turn_running: false,
      active_turn_id: "",
      has_open_decision: false,
      pending_inputs: 0,
      file_restore_eligible: true,
      file_restore_ineligible_reason: "",
      has_hidden_conflicts: false,
      conflicting_sessions: [],
      head_moved: false,
      restore_plan_digest: "sha256:digest",
      files_to_restore: [{ path: "a.ts", action: "modified", insertions: 3, deletions: 1 }],
      files_next_cursor: "",
      files_truncated: false,
      total_files_to_restore: 1,
      recovery_checkout_root: "/work/repo ",
      recovery_token: "sha256:recovery-tok-01",
    });
    const preview = await previewSessionRewind(WORKSPACE_ID, "sess-001", {
      message_id: "msg-1",
      files_limit: 200,
    });
    expect(preview.restore_plan_digest).toBe("sha256:digest");
    expect(preview.recovery_checkout_root).toBe("/work/repo ");
    expect(preview.recovery_token).toBe("sha256:recovery-tok-01");
    await expectFetchRequest({
      callIndex: 1,
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/rewind/preview",
      body: { message_id: "msg-1", files_limit: 200 },
    });

    mockJsonResponse({
      recovered: true,
      checkout_root: "/tmp/wt",
      unpinned_refs: 0,
      acknowledged_records: 1,
      acknowledged_recovery_ids: ["rec-001"],
      pending_cleanup_refs: 1,
    });
    const recovered = await recoverCheckoutRewind(
      WORKSPACE_ID,
      {
        checkout_root: "/tmp/wt",
        acknowledge: true,
        recovery_token: "sha256:recovery-tok-01",
      },
      undefined,
      undefined,
      "work"
    );
    expect(recovered).toEqual({
      recovered: true,
      checkout_root: "/tmp/wt",
      unpinned_refs: 0,
      acknowledged_records: 1,
      acknowledged_recovery_ids: ["rec-001"],
      pending_cleanup_refs: 1,
    });
    await expectFetchRequest({
      callIndex: 2,
      method: "POST",
      path: "/api/workspaces/ws_alpha/checkpoints/recover?profile=work",
      body: {
        checkout_root: "/tmp/wt",
        acknowledge: true,
        recovery_token: "sha256:recovery-tok-01",
      },
    });
  });

  it("rejects malformed file rows and unpaged count mismatches in preview responses", async () => {
    const basePreview = {
      target_message_id: "msg-1",
      target_prompt_preview: "Auth fix",
      target_attachment_count: 0,
      transcript_epoch: 2,
      generation: 9,
      max_sequence: 80,
      discarded_turns: 1,
      discarded_messages: 2,
      active_turn_running: false,
      active_turn_id: "",
      has_open_decision: false,
      pending_inputs: 0,
      file_restore_eligible: true,
      file_restore_ineligible_reason: "",
      has_hidden_conflicts: false,
      conflicting_sessions: [],
      head_moved: false,
      restore_plan_digest: "sha256:digest",
      files_next_cursor: "",
      files_truncated: false,
      total_files_to_restore: 1,
    };

    // Malformed row (unknown action) must reject the entire preview payload instead of coercing.
    mockJsonResponse({
      ...basePreview,
      files_to_restore: [{ path: "a.ts", action: "renamed" }],
    });
    await expect(
      previewSessionRewind(WORKSPACE_ID, "sess-001", { message_id: "msg-1" })
    ).rejects.toThrow("invalid response payload");

    // Malformed row (missing/blank path) must reject the entire preview payload.
    mockJsonResponse({
      ...basePreview,
      files_to_restore: [{ path: "   ", action: "modified" }],
    });
    await expect(
      previewSessionRewind(WORKSPACE_ID, "sess-001", { message_id: "msg-1" })
    ).rejects.toThrow("invalid response payload");

    // Unpaged !files_truncated count mismatch must reject.
    mockJsonResponse({
      ...basePreview,
      files_to_restore: [{ path: "a.ts", action: "modified" }],
      files_truncated: false,
      total_files_to_restore: 2,
    });
    await expect(
      previewSessionRewind(WORKSPACE_ID, "sess-001", { message_id: "msg-1" })
    ).rejects.toThrow("invalid response payload");

    // Omitted files_to_restore when total_files_to_restore === 0 remains valid.
    mockJsonResponse({
      ...basePreview,
      file_restore_eligible: false,
      total_files_to_restore: 0,
    });
    const zeroFiles = await previewSessionRewind(WORKSPACE_ID, "sess-001", {
      message_id: "msg-1",
    });
    expect(zeroFiles.files_to_restore).toEqual([]);
    expect(zeroFiles.total_files_to_restore).toBe(0);

    // Paged final page (files_cursor set, files_truncated: false) may carry fewer items than total.
    mockJsonResponse({
      ...basePreview,
      files_to_restore: [{ path: "tail.ts", action: "created" }],
      files_truncated: false,
      total_files_to_restore: 3,
    });
    const pagedTail = await previewSessionRewind(WORKSPACE_ID, "sess-001", {
      message_id: "msg-1",
      files_cursor: "cur-page-2",
    });
    expect(pagedTail.files_to_restore).toEqual([{ path: "tail.ts", action: "created" }]);
  });
});

describe("session input queue operations", () => {
  const input = {
    delivery: "after_turn" as const,
    enqueued_at: "2026-08-03T18:00:00Z",
    id: "input-001",
    mode: "queue" as const,
    queue_generation: 2,
    session_id: "sess-001",
    status: "queued",
    text: "Run the next check.",
  };

  it("lists the daemon-owned pending queue in workspace scope", async () => {
    mockJsonResponse({ inputs: [input] });

    await expect(fetchSessionInputs(WORKSPACE_ID, "sess-001")).resolves.toEqual({
      inputs: [input],
    });

    await expectFetchRequest({
      path: "/api/workspaces/ws_alpha/sessions/sess-001/prompt/queue",
    });
  });

  it("replaces the exact queued entry with a fresh durable identity", async () => {
    const replacement = { ...input, id: "input-002", text: "Run focused tests." };
    mockJsonResponse({ input: replacement });

    await expect(
      replaceSessionInput(WORKSPACE_ID, "sess-001", input.id, {
        idempotency_key: "idem-edit-001",
        message_id: "message-edit-001",
        text: replacement.text,
      })
    ).resolves.toEqual(replacement);

    await expectFetchRequest({
      body: {
        idempotency_key: "idem-edit-001",
        message_id: "message-edit-001",
        text: replacement.text,
      },
      method: "PUT",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/prompt/queue/input-001",
    });
  });

  it("Should distinguish a missing queue entry from a missing session", async () => {
    const request = { idempotency_key: "idem-1", message_id: "message-1", text: input.text };
    for (const mutate of [
      () => replaceSessionInput(WORKSPACE_ID, "sess-001", input.id, request),
      () => promoteSessionInputToSteer(WORKSPACE_ID, "sess-001", input.id, request),
      () => cancelQueuedSessionPrompt(WORKSPACE_ID, "sess-001", input.id),
    ]) {
      mockJsonResponse({ error: "queue entry not found" }, { status: 404 });
      const result = mutate();
      await expect(result).rejects.toMatchObject({ status: 404 });
      await expect(result).rejects.not.toBeInstanceOf(SessionNotFoundError);
    }
    mockJsonResponse({ error: "Session not found", code: "session_not_found" }, { status: 404 });
    await expect(fetchSessionInputs(WORKSPACE_ID, "sess-001")).rejects.toBeInstanceOf(
      SessionNotFoundError
    );
  });

  it("promotes and cancels the exact queued entry", async () => {
    mockJsonResponse({
      prompt: {
        delivery: "interrupt_then_prompt",
        idempotency_key: "idem-steer-001",
        message_id: "message-steer-001",
        replayed: false,
        status: "steering",
      },
    });

    await promoteSessionInputToSteer(WORKSPACE_ID, "sess-001", input.id, {
      expected_turn_id: "turn-active",
      idempotency_key: "idem-steer-001",
      message_id: "message-steer-001",
      text: input.text,
    });

    await expectFetchRequest({
      body: {
        expected_turn_id: "turn-active",
        idempotency_key: "idem-steer-001",
        message_id: "message-steer-001",
        text: input.text,
      },
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/prompt/queue/input-001/steer",
    });

    mockJsonResponse({
      prompt: {
        delivery: "none",
        idempotency_key: "",
        message_id: "",
        replayed: false,
        status: "canceled",
      },
    });
    await cancelQueuedSessionPrompt(WORKSPACE_ID, "sess-001", input.id);

    await expectFetchRequest({
      callIndex: 1,
      method: "DELETE",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/prompt/queue/input-001",
    });
  });
});

describe("fetchSessionRecap", () => {
  it("calls GET recap endpoint with limit", async () => {
    const recap = {
      session: mockSession,
      recent_markers: [],
      recent_messages: [],
      pending_inputs: 0,
      pending_markers: 0,
      snapshot: {
        generated_at: "2026-04-01T01:00:00Z",
        event_cursor: 4,
        transcript_cursor: 4,
        queue_generation: 0,
        consistency: "read_snapshot",
      },
    };
    mockJsonResponse({ recap });

    const result = await fetchSessionRecap(WORKSPACE_ID, "sess-001", 5);

    expect(result).toEqual(recap);
    const request = fetchRequest();
    const url = new URL(request.url);
    expect(request.method).toBe("GET");
    expect(url.pathname).toBe("/api/workspaces/ws_alpha/sessions/sess-001/recap");
    expect(url.searchParams.get("limit")).toBe("5");
  });
});

describe("repairSession", () => {
  it("calls POST repair endpoint with query flags and returns the repair payload", async () => {
    mockJsonResponse({ repair: mockRepair });

    const result = await repairSession(WORKSPACE_ID, "sess-001", {
      dry_run: true,
      force: true,
    });

    expect(result).toEqual(mockRepair);
    const request = fetchRequest();
    const url = new URL(request.url);
    expect(request.method).toBe("POST");
    expect(url.pathname).toBe("/api/workspaces/ws_alpha/sessions/sess-001/repair");
    expect(url.searchParams.get("dry_run")).toBe("true");
    expect(url.searchParams.get("force")).toBe("true");
  });

  it("throws 404 error for unknown session", async () => {
    mockJsonResponse({ error: "Session not found", code: "session_not_found" }, { status: 404 });

    const failed = repairSession(WORKSPACE_ID, "unknown");
    await expect(failed).rejects.toBeInstanceOf(SessionNotFoundError);
    await expect(failed).rejects.toThrow("Session not found: unknown");
  });

  it("throws typed adapter error for non-404 failures", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(new Response(null, { status: 500 }));

    await expect(repairSession(WORKSPACE_ID, "sess-001")).rejects.toBeInstanceOf(SessionApiError);
    await expect(repairSession(WORKSPACE_ID, "sess-001")).rejects.toMatchObject({
      message: 'Failed to repair session "sess-001": 500',
      status: 500,
      sessionId: "sess-001",
    });
  });

  it("passes abort signal to fetch", async () => {
    mockJsonResponse({ repair: mockRepair });

    const controller = new AbortController();
    await repairSession(WORKSPACE_ID, "sess-001", {}, controller.signal);

    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/repair",
      signal: controller.signal,
    });
  });
});

describe("clearSessionConversation", () => {
  it("calls POST clear endpoint and returns the refreshed session payload", async () => {
    mockJsonResponse({ session: mockSession });

    const result = await clearSessionConversation(WORKSPACE_ID, "sess-001");

    expect(result).toEqual(mockSession);
    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/clear",
    });
  });

  it("throws 409 when a prompt is still running", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(new Response(null, { status: 409 }));

    await expect(clearSessionConversation(WORKSPACE_ID, "sess-001")).rejects.toThrow(
      'Cannot clear session "sess-001" while a prompt is still running'
    );
  });

  it("throws on invalid response payload", async () => {
    mockJsonResponse({ nope: true });

    await expect(clearSessionConversation(WORKSPACE_ID, "sess-001")).rejects.toThrow(
      'Failed to clear session "sess-001": invalid response payload'
    );
  });
});

describe("fetchSessionEvents", () => {
  const mockEvents = [
    {
      id: "evt-1",
      session_id: "sess-001",
      sequence: 1,
      turn_id: "turn-1",
      type: "agent_message",
      agent_name: "claude-agent",
      content: { text: "Hello" },
      timestamp: "2026-04-01T00:00:00Z",
    },
  ];

  it("returns parsed events array", async () => {
    mockJsonResponse({ events: mockEvents });

    const result = await fetchSessionEvents(WORKSPACE_ID, "sess-001");

    expect(result).toEqual(mockEvents);
    await expectFetchRequest({ path: "/api/workspaces/ws_alpha/sessions/sess-001/events" });
  });

  it("passes query params correctly", async () => {
    mockJsonResponse({ events: [] });

    await fetchSessionEvents(WORKSPACE_ID, "sess-001", {
      since: "2026-04-01T00:00:00Z",
      limit: 50,
      after_sequence: 10,
      type: "agent_message",
      agent_name: "claude-agent",
      turn_id: "turn-1",
    });

    const request = fetchRequest();
    const url = new URL(request.url);
    expect(url.pathname).toBe("/api/workspaces/ws_alpha/sessions/sess-001/events");
    expect(url.searchParams.get("since")).toBe("2026-04-01T00:00:00Z");
    expect(url.searchParams.get("limit")).toBe("50");
    expect(url.searchParams.get("after_sequence")).toBe("10");
    expect(url.searchParams.get("type")).toBe("agent_message");
    expect(url.searchParams.get("agent_name")).toBe("claude-agent");
    expect(url.searchParams.get("turn_id")).toBe("turn-1");
  });

  it("omits undefined params", async () => {
    mockJsonResponse({ events: [] });

    await fetchSessionEvents(WORKSPACE_ID, "sess-001", { limit: 10 });

    const request = fetchRequest();
    const url = new URL(request.url);
    expect(url.searchParams.get("limit")).toBe("10");
    expect(url.searchParams.has("since")).toBe(false);
    expect(url.searchParams.has("type")).toBe(false);
  });

  it("throws 404 for unknown session", async () => {
    mockJsonResponse({ error: "Session not found", code: "session_not_found" }, { status: 404 });

    await expect(fetchSessionEvents(WORKSPACE_ID, "unknown")).rejects.toThrow(
      "Session not found: unknown"
    );
  });
});

describe("fetchSessionTranscript", () => {
  const mockTranscript = {
    epoch: 2,
    generation: 4,
    max_sequence: 12,
    has_older: true,
    next_before_sequence: 8,
    limit: 2,
    entries: [
      {
        sequence: 1,
        start_sequence: 1,
        message: {
          id: "evt-1",
          role: "assistant",
          parts: [{ type: "text", text: "Hello", state: "done" }],
        },
      },
      {
        sequence: 2,
        start_sequence: 2,
        message: {
          id: "tool-1",
          role: "assistant",
          parts: [
            {
              type: "tool-Read",
              toolCallId: "tool-1",
              state: "output-available",
              input: { file_path: "/tmp/file.ts" },
              output: {
                type: "tool_result",
                title: "Read",
                raw: { stdout: "done", file_path: "/tmp/file.ts" },
              },
            },
          ],
        },
      },
    ],
  };

  it.each(["dynamic-tool", "tool-Read"])(
    "restores %s metadata through reload and thread projection",
    async type => {
      const identity = {
        canonicalToolId: "Read",
        toolCategory: "read",
        toolKind: "read",
        toolIdentityStrength: 4,
        mcpServer: "files",
        mcpTool: "read",
        parentToolCallId: "parent",
        toolPresentation: { source: "curated", preview: "path" },
      };
      const lifecycle = { toolOutcome: "completed", toolVisibility: "internal" };
      const part = {
        type,
        toolName: "Read",
        toolCallId: "call",
        state: "output-available",
        input: {},
        output: "done",
        toolTarget: "path",
        callProviderMetadata: { compozy: { ...identity, toolTarget: "stale" } },
        resultProviderMetadata: { compozy: lifecycle },
      };
      const data = {
        type: "permission",
        request_id: "p",
        resolved_by: "rule",
        provider_tool_call_id: "call",
        original_denial_actor: "operator",
        decision: "allow-once",
      };
      mockJsonResponse({
        ...mockTranscript,
        entries: [
          {
            sequence: 1,
            start_sequence: 1,
            message: {
              id: "a",
              role: "assistant",
              parts: [part, { type: "data-compozy-permission", data }],
            },
          },
        ],
      });
      const result = await fetchSessionTranscript(WORKSPACE_ID, "sess-001", { limit: 2 });
      const message = result.entries[0]!.message;
      const expected = { ...identity, ...lifecycle, toolTarget: "path" };
      expect(message.parts[0]).toMatchObject({ ...expected, type });
      expect(message.parts[1]).toMatchObject({ data });
      expect(toTimelineParts(toReadonlyThreadMessages([message])[0]!)[0]).toMatchObject({
        ...expected,
        kind: "tool",
        toolName: "Read",
      });
    }
  );

  it("preserves transcript fences, page metadata, and stable entry sequences", async () => {
    mockJsonResponse(mockTranscript);

    const result = await fetchSessionTranscript(WORKSPACE_ID, "sess-001", {
      before_sequence: 20,
      limit: 2,
    });

    expect(result).toEqual(mockTranscript);
    expect(result.entries.map(entry => entry.start_sequence)).toEqual([1, 2]);
    const url = new URL(fetchRequest().url);
    expect(url.pathname).toBe("/api/workspaces/ws_alpha/sessions/sess-001/transcript");
    expect(Object.fromEntries(url.searchParams)).toEqual({
      before_sequence: "20",
      limit: "2",
      tool_images: "reference",
    });
  });

  it("asks for image references in the inherited transcript of a Global session", async () => {
    mockJsonResponse(mockTranscript);

    await fetchSessionInheritedTranscript("", "sess-001", { limit: 2 });

    const url = new URL(fetchRequest().url);
    expect(url.pathname).toBe("/api/sessions/sess-001/transcript/inherited");
    expect(Object.fromEntries(url.searchParams)).toEqual({
      all_profiles: "true",
      limit: "2",
      tool_images: "reference",
    });
  });

  it("returns an empty transcript without treating it as an invalid AI SDK message list", async () => {
    const empty = {
      entries: [],
      epoch: 1,
      generation: 1,
      max_sequence: 0,
      has_older: false,
      limit: 200,
    };
    mockJsonResponse(empty);

    const result = await fetchSessionTranscript(WORKSPACE_ID, "sess-001");

    expect(result).toEqual(empty);
    await expectFetchRequest({
      path: "/api/workspaces/ws_alpha/sessions/sess-001/transcript?tool_images=reference",
    });
  });

  it("returns CompozyOS errored tool parts with raw output payloads", async () => {
    const blockedTranscript = {
      epoch: 1,
      generation: 1,
      max_sequence: 1,
      has_older: false,
      limit: 200,
      entries: [
        {
          sequence: 1,
          start_sequence: 1,
          message: {
            id: "blocked-turn",
            role: "assistant",
            parts: [
              {
                type: "tool-Attempt blocked terminal write",
                toolCallId: "tool-blocked-1",
                state: "output-error",
                input: { command: "touch browser-blocked.txt" },
                output: {
                  type: "tool_result",
                  title: "Attempt blocked terminal write",
                  error: "terminal/create denied before writing workspace marker",
                },
                errorText: "terminal/create denied before writing workspace marker",
              },
              {
                type: "text",
                text: "Permission blocked diagnostic: terminal/create denied before writing workspace marker.",
                state: "done",
              },
            ],
          },
        },
      ],
    };
    mockJsonResponse(blockedTranscript);

    const result = await fetchSessionTranscript(WORKSPACE_ID, "sess-001");

    expect(result).toEqual(blockedTranscript);
    expect(result.entries[0]?.message.parts).toHaveLength(2);
    expect(result.entries[0]?.message.parts?.[1]).toMatchObject({
      text: "Permission blocked diagnostic: terminal/create denied before writing workspace marker.",
      type: "text",
    });
  });

  // Invariant (S18): a compaction item survives transcript normalization whole — the
  // `system` role, the agent's own (vendor) status, and the optional summary and error.
  it("Should carry compaction items with any agent status through normalization", async () => {
    const compactionTranscript = {
      epoch: 1,
      generation: 1,
      max_sequence: 3,
      has_older: false,
      limit: 200,
      entries: ["in_progress", "compaction_paused", "failed"].map((status, index) => ({
        sequence: index + 1,
        start_sequence: index + 1,
        message: {
          id: `compaction:c${index}`,
          role: "system",
          parts: [
            {
              type: "data-compozy-compaction",
              id: `c${index}`,
              data: {
                kind: "compaction",
                compaction_id: `c${index}`,
                status,
                started_at: "2026-10-08T14:02:11Z",
                ...(status === "failed" ? { error: "context window exceeded" } : {}),
              },
            },
          ],
        },
      })),
    };
    mockJsonResponse(compactionTranscript);

    const result = await fetchSessionTranscript(WORKSPACE_ID, "sess-001");

    expect(result).toEqual(compactionTranscript);
  });

  it("throws 404 for unknown session", async () => {
    mockJsonResponse({ error: "Session not found", code: "session_not_found" }, { status: 404 });

    await expect(fetchSessionTranscript(WORKSPACE_ID, "unknown")).rejects.toThrow(
      "Session not found: unknown"
    );
  });
});

// Invariant: usage reads preserve the aggregate/context and turn-union contracts through their workspace-scoped HTTP routes.
// Owner and canonical suite: session API adapter; MSW supplies only the transport boundary.

describe("session context HTTP adapters", () => {
  it("Should read context and union turns and preserve workspace errors", async () => {
    vi.stubGlobal(
      "fetch",
      createMswFetch(() =>
        sessionContextHandlers(new Map([[primarySessionFixture.id, primarySessionFixture]]))
      )
    );
    const workspace = primarySessionFixture.workspace_id!;
    await expect(fetchSessionUsage(workspace, primarySessionFixture.id)).resolves.toEqual(
      sessionContextUsageFixture
    );
    await expect(fetchSessionUsageTurns(workspace, primarySessionFixture.id)).resolves.toEqual(
      sessionContextTurnsFixture
    );
    await expect(
      fetchSessionUsageTurns("foreign-workspace", primarySessionFixture.id)
    ).rejects.toBeInstanceOf(SessionNotFoundError);
  });
});

describe("searchSessionFiles", () => {
  it("Should search a session's files across profiles so non-default profile sessions resolve", async () => {
    mockJsonResponse({ entries: [], truncated: false });
    await searchSessionFiles(WORKSPACE_ID, "sess-001", { q: "main", limit: 50 });
    await expectFetchRequest({
      path: "/api/workspaces/ws_alpha/sessions/sess-001/files?q=main&limit=50&all_profiles=true",
    });
  });
});

describe("profile-bound session monitors", () => {
  // Without a selector the daemon reads only the default profile, so other-profile sessions 404.
  it("reads the session's monitors across profiles and cancels in its owner's profile", async () => {
    mockJsonResponse({ monitors: [] });
    await fetchSessionMonitors(WORKSPACE_ID, "sess-001");
    await expectFetchRequest({
      path: "/api/workspaces/ws_alpha/sessions/sess-001/monitors?all_profiles=true",
    });
    mockJsonResponse({ monitor: { monitor_id: "mon-1", status: "canceled" } });
    await cancelSessionMonitor(WORKSPACE_ID, "sess-001", "design", "mon-1");
    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/monitors/mon-1/cancel?profile=design",
      callIndex: 1,
    });
  });

  it("reports a missing session on the list and a settled monitor on cancel", async () => {
    mockJsonResponse({ error: "Session not found", code: "session_not_found" }, { status: 404 });
    await expect(fetchSessionMonitors(WORKSPACE_ID, "sess-001")).rejects.toBeInstanceOf(
      SessionNotFoundError
    );
    mockJsonResponse({ error: "monitor not found" }, { status: 404 });
    const canceled = cancelSessionMonitor(WORKSPACE_ID, "sess-001", "design", "mon-1");
    await expect(canceled).rejects.toBeInstanceOf(SessionApiError);
    await expect(canceled).rejects.not.toBeInstanceOf(SessionNotFoundError);
  });
});

describe("session processes", () => {
  // A User session reports an empty workspace_id; its process routes live under @user.
  it("reads and stops a User session's processes under @user in its owner's profile", async () => {
    mockJsonResponse({ supported: true, scanned_at: "2026-10-29T12:00:00Z", items: [] });
    await fetchSessionProcesses("", "sess-001", "design");
    await expectFetchRequest({
      path: "/api/workspaces/%40user/sessions/sess-001/processes?profile=design",
    });
    mockJsonResponse({ supported: true, results: [] });
    await terminateSessionProcesses("", "sess-001", "design", { all: true });
    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/%40user/sessions/sess-001/processes/terminate?profile=design",
      callIndex: 1,
      body: { all: true },
    });
  });

  it("Should keep aggregate termination batches within each target profile", async () => {
    const targets = ["default", "design", "default"].map((profile, index) => ({
      pid: 2000 + index,
      started_at: "2026-10-29T12:00:00Z",
      profile,
    }));
    vi.mocked(globalThis.fetch).mockImplementation(async input => {
      const request = input as Request;
      const profile = new URL(request.url).searchParams.get("profile");
      const body = (await request.clone().json()) as {
        targets: { pid: number; started_at: string }[];
      };
      for (const target of body.targets) {
        expect(profile).toBe(targets.find(item => item.pid === target.pid)?.profile);
        expect(target).not.toHaveProperty("profile");
      }
      return new Response(
        JSON.stringify({
          supported: true,
          results: body.targets.map(target => ({ ...target, outcome: "terminated" })),
        }),
        { status: 200, headers: { "Content-Type": "application/json" } }
      );
    });
    const response = await terminateProcesses(targets);
    expect(globalThis.fetch).toHaveBeenCalledTimes(3);
    expect(response.results.map(result => result.pid)).toEqual(targets.map(target => target.pid));
  });

  // The operator route takes at most 100 targets; Stop all over more must still stop every one.
  it("stops left-running processes in sequential batches the route accepts and answers once per target", async () => {
    const targets = Array.from({ length: 250 }, (_, index) => ({
      pid: 1000 + index,
      started_at: "2026-10-29T12:00:00Z",
    }));
    let inFlight = 0;
    let maxInFlight = 0;
    vi.mocked(globalThis.fetch).mockImplementation(async input => {
      inFlight += 1;
      maxInFlight = Math.max(maxInFlight, inFlight);
      await new Promise(resolve => setTimeout(resolve, 0));
      inFlight -= 1;
      const body = (await (input as Request).clone().json()) as { targets: typeof targets };
      if (body.targets[0]!.pid === 1100) {
        return new Response(JSON.stringify({ error: "scan unavailable" }), {
          status: 503,
          headers: { "Content-Type": "application/json" },
        });
      }
      return new Response(
        JSON.stringify({
          supported: true,
          results: body.targets.map(target => ({ ...target, outcome: "terminated" })),
        }),
        { status: 200, headers: { "Content-Type": "application/json" } }
      );
    });

    const response = await terminateProcesses(targets);

    const sizes = await Promise.all(
      vi.mocked(globalThis.fetch).mock.calls.map(async ([input]) => {
        const request = input as Request;
        expect(new URL(request.url).pathname).toBe("/api/processes/terminate");
        return ((await request.clone().json()) as { targets: unknown[] }).targets.length;
      })
    );
    expect(sizes).toEqual([100, 100, 50]);
    // Batches go one after another, never piling up on the daemon.
    expect(maxInFlight).toBe(1);
    expect(response.results.map(result => result.pid)).toEqual(targets.map(target => target.pid));
    const refused = response.results.filter(result => result.outcome === "failed");
    expect(refused).toHaveLength(100);
    expect(refused[0]).toMatchObject({ pid: 1100, error: "scan unavailable" });
    expect(response.results.filter(result => result.outcome === "terminated")).toHaveLength(150);
  });

  it("rejects with the daemon's refusal when no batch is accepted", async () => {
    mockJsonResponse({ error: "operator scope required" }, { status: 403 });
    await expect(
      terminateProcesses(
        Array.from({ length: 201 }, (_, index) => ({
          pid: 1000 + index,
          started_at: "2026-10-29T12:00:00Z",
        }))
      )
    ).rejects.toThrow("operator scope required");
  });
});

describe("profile-bound subagents", () => {
  it("reads the identified parent's roster across profiles and cancels in its owner's profile", async () => {
    mockJsonResponse({ subagents: [], next_cursor: null });
    await fetchSessionSubagents(WORKSPACE_ID, "sess-001", { limit: 200, cursor: "next" });
    await expectFetchRequest({
      path: "/api/workspaces/ws_alpha/sessions/sess-001/subagents?all_profiles=true&limit=200&cursor=next",
    });
    mockJsonResponse({ subagent_id: "sub-1", status: "cancel_requested" }, { status: 202 });
    await cancelSubagent(WORKSPACE_ID, "sub-1", "design");
    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/subagents/sub-1/cancel?profile=design",
      callIndex: 1,
      body: { reason: "" },
    });
  });

  it("deletes a delegated subagent and surfaces the provider-native refusal", async () => {
    mockEmptyResponse({ status: 204 });
    await deleteSubagent(WORKSPACE_ID, "sub-1", "design");
    await expectFetchRequest({
      method: "DELETE",
      path: "/api/workspaces/ws_alpha/subagents/sub-1?profile=design",
    });

    mockJsonResponse(
      { code: "subagent_not_deletable", message: "Provider-native subagents follow their turn" },
      { status: 409 }
    );
    const failure = await deleteSubagent(WORKSPACE_ID, "sub-2", "design").catch(error => error);
    expect(failure).toBeInstanceOf(SessionApiError);
    expect(failure).toMatchObject({ status: 409, code: "subagent_not_deletable" });
  });

  it("archives, unarchives, and renames a subagent in its owner's profile", async () => {
    mockJsonResponse({});
    await archiveSubagent(WORKSPACE_ID, "sub-1", "design");
    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/subagents/sub-1/archive?profile=design",
    });
    mockJsonResponse({});
    await unarchiveSubagent(WORKSPACE_ID, "sub-1", "design");
    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/subagents/sub-1/unarchive?profile=design",
      callIndex: 1,
    });
    mockJsonResponse({});
    await renameSubagent(WORKSPACE_ID, "sub-1", "design", "Audit the rail");
    await expectFetchRequest({
      method: "PATCH",
      path: "/api/workspaces/ws_alpha/subagents/sub-1?profile=design",
      callIndex: 2,
      body: { title: "Audit the rail" },
    });

    mockJsonResponse(
      { code: "subagent_archive_requires_settled", message: "Subagent is still running" },
      { status: 409 }
    );
    const failure = await archiveSubagent(WORKSPACE_ID, "sub-2", "design").catch(error => error);
    expect(failure).toMatchObject({ status: 409, code: "subagent_archive_requires_settled" });
  });

  it("deletes a subagent session through the roster row that names it", async () => {
    vi.mocked(globalThis.fetch)
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            subagents: [
              { subagent_id: "sub-1", child_session_id: "child-1" },
              { subagent_id: "sub-2", child_session_id: "child-2" },
            ],
            next_cursor: null,
          }),
          { status: 200, headers: { "Content-Type": "application/json" } }
        )
      )
      .mockResolvedValueOnce(new Response(null, { status: 204 }));
    // The confirmed tree and process answers ride the row delete: one request, one commit.
    await expect(
      deleteSubagentOfChildSession(WORKSPACE_ID, "sess-001", "child-2", "design", undefined, {
        withChildren: true,
        processes: "terminate",
      })
    ).resolves.toBe(true);
    await expectFetchRequest({
      path: "/api/workspaces/ws_alpha/sessions/sess-001/subagents?all_profiles=true&origin=delegated&archived=include&limit=200",
    });
    await expectFetchRequest({
      method: "DELETE",
      path: "/api/workspaces/ws_alpha/subagents/sub-2?profile=design&with_children=true&processes=terminate",
      callIndex: 1,
    });

    mockJsonResponse({ subagents: [], next_cursor: null });
    await expect(
      deleteSubagentOfChildSession(WORKSPACE_ID, "sess-001", "child-9", "design")
    ).resolves.toBe(false);
    expect(globalThis.fetch).toHaveBeenCalledTimes(3);
  });

  // Invariant: a retry after a failed row delete reuses the row it resolved, without a roster
  // read, so the retry does not depend on the roster still naming the child.
  it("retries a failed subagent session delete on the row it resolved", async () => {
    const json = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "Content-Type": "application/json" },
      });
    vi.mocked(globalThis.fetch)
      .mockResolvedValueOnce(
        json({ subagents: [{ subagent_id: "sub-7", child_session_id: "child-7" }] })
      )
      .mockResolvedValueOnce(
        json({ code: "process_termination_unverified", message: "Not verified" }, 409)
      )
      .mockResolvedValueOnce(new Response(null, { status: 204 }));
    const remove = () =>
      deleteSubagentOfChildSession(WORKSPACE_ID, "sess-001", "child-7", "design", undefined, {
        processes: "terminate",
      });
    await expect(remove()).rejects.toMatchObject({ status: 409 });
    await expect(remove()).resolves.toBe(true);
    expect(globalThis.fetch).toHaveBeenCalledTimes(3);
    await expectFetchRequest({
      method: "DELETE",
      path: "/api/workspaces/ws_alpha/subagents/sub-7?profile=design&processes=terminate",
      callIndex: 2,
    });
  });

  // Invariant: a subagent child session whose parent is gone still deletes: a 404 on the parent's
  // roster read answers `false`, so the caller falls back to the plain session delete. Other
  // roster failures (403) and a failed row delete stay errors.
  it("falls back to a plain session delete only when the parent is gone", async () => {
    mockJsonResponse({ code: "session_not_found", message: "Session not found" }, { status: 404 });
    await expect(
      deleteSubagentOfChildSession(WORKSPACE_ID, "sess-gone", "child-1", "design")
    ).resolves.toBe(false);

    mockJsonResponse({ code: "forbidden", message: "Forbidden" }, { status: 403 });
    await expect(
      deleteSubagentOfChildSession(WORKSPACE_ID, "sess-001", "child-1", "design")
    ).rejects.toMatchObject({ status: 403 });

    // One response per request: the roster read finds the row, the row delete answers 404.
    const json = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "Content-Type": "application/json" },
      });
    vi.mocked(globalThis.fetch)
      .mockResolvedValueOnce(
        json({ subagents: [{ subagent_id: "sub-1", child_session_id: "child-1" }] })
      )
      .mockResolvedValueOnce(
        json({ code: "subagent_not_found", message: "Subagent not found" }, 404)
      );
    await expect(
      deleteSubagentOfChildSession(WORKSPACE_ID, "sess-001", "child-1", "design")
    ).rejects.toMatchObject({ status: 404, code: "subagent_not_found" });
  });
});

describe("computer-scoped folder, pin, Later and lifecycle adapters (T-F1)", () => {
  const folder = {
    id: "fold-1",
    name: "Release",
    workspace_id: WORKSPACE_ID,
    profile_id: "default",
    position: 0,
    session_count: 0,
    created_at: "2026-10-01T00:00:00Z",
    updated_at: "2026-10-01T00:00:00Z",
  };
  const scope = { workspaceId: WORKSPACE_ID, profile: "default" };
  const layout = { folders: [], placements: [] };

  it("Routes session adapters through their owning computer", async () => {
    const cases: ReadonlyArray<{
      name: string;
      method: string;
      path: string;
      response: unknown;
      empty?: boolean;
      call: (computerId?: ComputerId) => Promise<unknown>;
    }> = [
      {
        name: "fetchSessionFolders",
        method: "GET",
        path: `/api/workspaces/${WORKSPACE_ID}/session-folders?profile=default`,
        response: { folders: [folder] },
        call: computerId => fetchSessionFolders(scope, undefined, computerId),
      },
      {
        name: "createSessionFolder",
        method: "POST",
        path: `/api/workspaces/${WORKSPACE_ID}/session-folders?profile=default`,
        response: { folder },
        call: computerId => createSessionFolder(scope, "Release", computerId),
      },
      {
        name: "renameSessionFolder",
        method: "PATCH",
        path: `/api/workspaces/${WORKSPACE_ID}/session-folders/fold-1?profile=default`,
        response: { folder },
        call: computerId => renameSessionFolder(scope, "fold-1", "Renamed", computerId),
      },
      {
        name: "deleteSessionFolder",
        method: "DELETE",
        path: `/api/workspaces/${WORKSPACE_ID}/session-folders/fold-1?profile=default`,
        response: { folders: [] },
        call: computerId => deleteSessionFolder(scope, "fold-1", computerId),
      },
      {
        name: "reorderSessionFolders",
        method: "PUT",
        path: `/api/workspaces/${WORKSPACE_ID}/session-order/folders?profile=default`,
        response: { folders: [folder] },
        call: computerId => reorderSessionFolders(scope, ["fold-1"], computerId),
      },
      {
        name: "reorderSessions",
        method: "PUT",
        path: `/api/workspaces/${WORKSPACE_ID}/session-order/sessions?profile=default`,
        response: { folders: [folder] },
        call: computerId => reorderSessions(scope, null, ["sess-001"], computerId),
      },
      {
        name: "reorderPinnedSessions",
        method: "PUT",
        path: `/api/workspaces/${WORKSPACE_ID}/session-order/sessions?profile=default`,
        response: { folders: [folder] },
        call: computerId => reorderPinnedSessions(scope, ["sess-001"], computerId),
      },
      {
        name: "moveSessionToFolder",
        method: "POST",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001/move?profile=default`,
        response: { folders: [folder] },
        call: computerId => moveSessionToFolder(scope, "sess-001", "fold-1", computerId),
      },
      {
        name: "fetchWorkspaceLayout",
        method: "GET",
        path: "/api/workspace-folders?profile=default",
        response: layout,
        call: computerId => fetchWorkspaceLayout("default", undefined, computerId),
      },
      {
        name: "createWorkspaceFolder",
        method: "POST",
        path: "/api/workspace-folders?profile=default",
        response: { folder },
        call: computerId => createWorkspaceFolder("default", "Core", undefined, computerId),
      },
      {
        name: "renameWorkspaceFolder",
        method: "PATCH",
        path: "/api/workspace-folders/pf-1?profile=default",
        response: { folder },
        call: computerId =>
          renameWorkspaceFolder("default", "pf-1", "Renamed", undefined, computerId),
      },
      {
        name: "deleteWorkspaceFolder",
        method: "DELETE",
        path: "/api/workspace-folders/pf-1?profile=default",
        response: layout,
        call: computerId => deleteWorkspaceFolder("default", "pf-1", undefined, computerId),
      },
      {
        name: "reorderWorkspaceFolders",
        method: "PUT",
        path: "/api/workspace-order/folders?profile=default",
        response: layout,
        call: computerId => reorderWorkspaceFolders("default", ["pf-1"], undefined, computerId),
      },
      {
        name: "reorderWorkspaces",
        method: "PUT",
        path: "/api/workspace-order/workspaces?profile=default",
        response: layout,
        call: computerId =>
          reorderWorkspaces("default", null, [WORKSPACE_ID], undefined, computerId),
      },
      {
        name: "moveWorkspace",
        method: "POST",
        path: "/api/workspace-order/move?profile=default",
        response: layout,
        call: computerId => moveWorkspace("default", WORKSPACE_ID, "pf-1", undefined, computerId),
      },
      {
        name: "setSessionPinned",
        method: "POST",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001/pin?profile=default`,
        response: { session: mockSession },
        call: computerId =>
          setSessionPinned(WORKSPACE_ID, "sess-001", "default", true, undefined, computerId),
      },
      {
        name: "moveSessionToLater",
        method: "POST",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001/later?profile=default`,
        response: { session: mockSession },
        call: computerId =>
          moveSessionToLater(WORKSPACE_ID, "sess-001", "default", {}, undefined, computerId),
      },
      {
        name: "resumeSessionFromLater",
        method: "POST",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001/resume-later?profile=default`,
        response: { session: mockSession },
        call: computerId =>
          resumeSessionFromLater(WORKSPACE_ID, "sess-001", "default", {}, undefined, computerId),
      },
      {
        name: "markSessionSeen",
        method: "POST",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001/mark-seen?profile=default`,
        response: { session: mockSession },
        call: computerId =>
          markSessionSeen(WORKSPACE_ID, "sess-001", "default", undefined, computerId),
      },
      {
        name: "deleteSession",
        method: "DELETE",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001?profile=default`,
        response: null,
        empty: true,
        call: computerId =>
          deleteSession(WORKSPACE_ID, "sess-001", "default", undefined, undefined, computerId),
      },
      {
        name: "renameSession",
        method: "PATCH",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001?profile=default`,
        response: { session: mockSession },
        call: computerId =>
          renameSession(
            WORKSPACE_ID,
            "sess-001",
            "default",
            { name: "New" },
            undefined,
            computerId
          ),
      },
      {
        name: "setSessionParent",
        method: "PUT",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001/parent?profile=default`,
        response: { session: mockSession },
        call: computerId =>
          setSessionParent(
            WORKSPACE_ID,
            "sess-001",
            "default",
            "sess-parent",
            undefined,
            computerId
          ),
      },
      {
        name: "clearSessionParent",
        method: "DELETE",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001/parent?profile=default`,
        response: { session: mockSession },
        call: computerId =>
          clearSessionParent(WORKSPACE_ID, "sess-001", "default", undefined, computerId),
      },
      {
        name: "setSessionRuntime",
        method: "PUT",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001/runtime`,
        response: { session: mockSession },
        call: computerId =>
          setSessionRuntime(
            WORKSPACE_ID,
            "sess-001",
            { expected_revision: 4, runtime: { provider: "codex" } },
            undefined,
            computerId
          ),
      },
      {
        name: "fetchSessionTranscriptOutline",
        method: "GET",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001/transcript/outline`,
        response: { entries: [] },
        call: computerId =>
          fetchSessionTranscriptOutline(WORKSPACE_ID, "sess-001", undefined, computerId),
      },
      {
        name: "searchSessionTranscript",
        method: "GET",
        path: "/api/sessions/sess-001/transcript/search?q=needle&all_profiles=true",
        response: { matches: [], truncated: false },
        call: computerId =>
          searchSessionTranscript("", "sess-001", { q: "needle" }, undefined, computerId),
      },
      {
        // UT-051: the component library and resolve routes of `openui` fences.
        name: "fetchSessionComponentLibrary",
        method: "GET",
        path: "/api/sessions/sess-001/components/library?profile=default",
        response: { root: "Card", library_schema: { $defs: {} }, components: [] },
        call: computerId =>
          fetchSessionComponentLibrary("sess-001", "default", undefined, computerId),
      },
      {
        name: "resolveSessionComponent",
        method: "POST",
        path: "/api/sessions/sess-001/components/resolve?profile=default",
        response: {
          record: {
            block_id: "cb_1",
            origin: "agent",
            component_id: "ext.linear.issue_card",
            title: "Linear issue",
            extension: "linear",
            openui_name: "Ext_Linear_IssueCard",
            fence_index: 0,
            node_path: "root/1",
            status: "ok",
            live: false,
          },
        },
        call: computerId =>
          resolveSessionComponent(
            "sess-001",
            "default",
            {
              entry_key: "msg-1",
              fence_index: 0,
              node_path: "root/1",
              component: "ext.linear.issue_card",
              props: { id: "ENG-142" },
            },
            undefined,
            computerId
          ),
      },
      {
        // UT-052: the component action routes and the approvals an action opens.
        name: "fetchSessionComponentActions",
        method: "GET",
        path: "/api/sessions/sess-001/components/cb_1/actions?profile=default",
        response: { available_action_ids: ["assign", "fix"] },
        call: computerId =>
          fetchSessionComponentActions("sess-001", "cb_1", "default", undefined, computerId),
      },
      {
        name: "runSessionComponentAction",
        method: "POST",
        path: "/api/sessions/sess-001/components/cb_1/actions/fix?profile=default",
        response: { result: { kind: "prompt_session", input_id: "in_1" } },
        call: computerId =>
          runSessionComponentAction(
            "sess-001",
            "cb_1",
            "fix",
            "default",
            { draft_variant: "warm" },
            computerId
          ),
      },
      {
        name: "fetchComponentToolApproval",
        method: "GET",
        path: "/api/tools/approvals/appr_1?profile=default",
        response: { approval_status: "pending" },
        call: computerId => fetchComponentToolApproval("appr_1", "default", undefined, computerId),
      },
      {
        name: "resolveComponentToolApproval",
        method: "POST",
        path: "/api/tools/approvals/appr_1/resolve?profile=default",
        response: { approval_status: "approved", execution_status: "dispatching" },
        call: computerId =>
          resolveComponentToolApproval("appr_1", "default", "approved", computerId),
      },
      {
        name: "stopSession",
        method: "POST",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001/stop?profile=default`,
        response: {
          session_id: "sess-001",
          state: "stopped",
          status: "stopped",
          verified: true,
          escalated: false,
        },
        call: computerId => stopSession(WORKSPACE_ID, "sess-001", "default", {}, computerId),
      },
      {
        name: "archiveSessionTree",
        method: "POST",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001/archive?profile=default&with_children=true`,
        response: { session: mockSession },
        call: computerId =>
          archiveSessionTree(
            WORKSPACE_ID,
            "sess-001",
            "default",
            undefined,
            false,
            undefined,
            computerId
          ),
      },
      {
        name: "deleteSessionTree",
        method: "DELETE",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001?profile=default&with_children=true`,
        response: null,
        empty: true,
        call: computerId =>
          deleteSessionTree(WORKSPACE_ID, "sess-001", "default", undefined, undefined, computerId),
      },
      {
        name: "listSessionDescendants",
        method: "GET",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001/descendants?profile=default`,
        response: { sessions: [] },
        call: computerId =>
          listSessionDescendants(WORKSPACE_ID, "sess-001", "default", undefined, computerId),
      },
      {
        name: "unarchiveSession",
        method: "POST",
        path: `/api/workspaces/${WORKSPACE_ID}/sessions/sess-001/unarchive?profile=default`,
        response: { session: mockSession },
        call: computerId =>
          unarchiveSession(WORKSPACE_ID, "sess-001", "default", undefined, computerId),
      },
      {
        name: "archiveStoppedSessions",
        method: "POST",
        path: "/api/sessions/archive-stopped?profile=default",
        response: { archived: [], skipped: [] },
        call: computerId =>
          archiveStoppedSessions("default", { kind: "all" }, undefined, computerId),
      },
    ];

    for (const [index, entry] of cases.entries()) {
      if (entry.empty) mockEmptyResponse();
      else mockJsonResponse(entry.response);
      await entry.call("cmp_devbox");
      await expectFetchRequest({
        method: entry.method,
        path: `/c/cmp_devbox${entry.path}`,
        callIndex: index * 2,
      });

      if (entry.empty) mockEmptyResponse();
      else mockJsonResponse(entry.response);
      await entry.call();
      await expectFetchRequest({
        method: entry.method,
        path: entry.path,
        callIndex: index * 2 + 1,
      });
    }
  });
});

describe("searchSessions", () => {
  it("declines the capabilities only on this computer, because an older version refuses the parameter", async () => {
    const answer = {
      index: { state: "ready", indexed_sessions: 0, total_sessions: 0 },
      query: { terms: [{ text: "needle" }], filters: [] },
      sessions: [],
      messages: [],
      targets: [],
      truncated: { sessions: false, messages: false, targets: false },
    };
    const query = { q: "needle", all_workspaces: true };

    mockJsonResponse(answer);
    await expect(searchSessions(query)).resolves.toEqual(answer);
    await expectFetchRequest({
      path: "/api/sessions/search?q=needle&all_workspaces=true&include_capabilities=false",
    });

    mockJsonResponse(answer);
    await expect(searchSessions(query, undefined, "cmp_devbox")).resolves.toEqual(answer);
    await expectFetchRequest({
      path: "/c/cmp_devbox/api/sessions/search?q=needle&all_workspaces=true",
      callIndex: 1,
    });

    const filtered = { ...query, badge: "running" };
    mockJsonResponse(answer);
    await searchSessions(filtered, undefined, "cmp_devbox");
    await expectFetchRequest({
      path: "/c/cmp_devbox/api/sessions/search?q=needle&all_workspaces=true",
      callIndex: 2,
    });
    mockJsonResponse(answer, { headers: { "X-Compozy-Session-Search-Filters": "badge" } });
    await searchSessions(query, undefined, "cmp_devbox");
    mockJsonResponse(answer);
    await searchSessions(filtered, undefined, "cmp_devbox");
    await expectFetchRequest({
      path: "/c/cmp_devbox/api/sessions/search?q=needle&all_workspaces=true&badge=running",
      callIndex: 4,
    });
  });
});

describe("session component live adapter", () => {
  it("preserves the decision on a rule change and rejects identity errors", async () => {
    const receipt = { approval_status: "approved", edited: true, decided_by: "human" };
    mockJsonResponse({ error: "approval_no_longer_valid", ...receipt }, { status: 409 });
    await expect(fetchComponentToolApproval("appr_1", "default")).resolves.toMatchObject({
      ...receipt,
      approval_id: "appr_1",
      execution_status: "failed",
      error: { code: "approval_no_longer_valid" },
    });

    mockJsonResponse({ code: "identity_required", error: "Missing identity" }, { status: 401 });
    await expect(fetchComponentToolApproval("appr_1", "default")).rejects.toMatchObject({
      status: 401,
      code: "identity_required",
    });
  });

  // UT-054
  it("builds the live routes under the session for local and remote sessions", async () => {
    const local: SessionComponentLiveTarget = {
      sessionId: "sess-001",
      blockId: "cb_1",
      profile: "default",
    };
    const remote: SessionComponentLiveTarget = { ...local, computerId: "cmp_devbox" };
    const source = { close: vi.fn() } as unknown as StreamEventSource;
    vi.mocked(createStreamEventSource).mockReturnValue(source);
    let callIndex = 0;

    for (const [target, prefix] of [
      [local, ""],
      [remote, "/c/cmp_devbox"],
    ] as const) {
      const base = `${prefix}/api/sessions/sess-001/components/cb_1/live`;
      mockJsonResponse({
        view_session: "vs_1",
        stream_token: "vst_1",
        live_token: "vlt_1",
        first_frame: { view_session: "vs_1", revision: "vr_1", generation: 0, handlers: [] },
      });
      await expect(openSessionComponentLive(target)).resolves.toMatchObject({
        view_session: "vs_1",
      });
      await expectFetchRequest({ method: "POST", path: `${base}?profile=default`, callIndex });
      callIndex += 1;

      expect(openSessionComponentLiveStream(target, "vs_1", "vst_1")).toBe(source);
      expect(createStreamEventSource).toHaveBeenLastCalledWith(
        `${base}/vs_1/stream?token=vst_1&profile=default`,
        { transport: "websocket" }
      );

      mockJsonResponse({ accepted: true }, { status: 202 });
      await admitSessionComponentLiveEvent(target, "vs_1", "vlt_1", {
        handler: "handler_1",
        args: [],
        revision: "vr_1",
        seq: 1,
      });
      const event = await expectFetchRequest({
        method: "POST",
        path: `${base}/vs_1/events?profile=default`,
        body: { handler: "handler_1", args: [], revision: "vr_1", seq: 1 },
        callIndex,
      });
      expect(event.headers.get("X-Compozy-Live-Token")).toBe("vlt_1");
      callIndex += 1;

      mockJsonResponse({ closed: true });
      await closeSessionComponentLive(target, "vs_1", "vlt_1");
      const close = await expectFetchRequest({
        method: "DELETE",
        path: `${base}/vs_1?profile=default`,
        callIndex,
      });
      expect(close.headers.get("X-Compozy-Live-Token")).toBe("vlt_1");
      callIndex += 1;
    }
  });
});
