// Suite: SessionRewindDialog (S4, UT-026)
// Invariant: preview locks fences/options/digest into one immutable submit attempt;
// >200 truncated plans require loading remaining files before file restore (resetting pages on
// rewind_plan_changed); ambiguous outcomes (408/429/network/5xx without rolled_back="true")
// preserve the exact attempt and keep mode switching disabled; only explicit authoritative refusal
// codes or rolled_back="true" unlock mode switching and fresh keys; 404 session_not_found is
// distinguished from 404 rewind_target_not_found; hidden conflicts stay generic; commit
// invalidates checkpoints and preview caches and emits conditional Copy discarded prompt toast.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { toast, UIProvider } from "@compozy/ui";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type {
  SessionRewindPreviewResponse,
  SessionRewindRequest,
  SessionRewindResult,
} from "../../adapters/session-rewind-api";
import { sessionKeys } from "../../lib/query-keys";
import { SessionRuntimeRenderProvider } from "../../lib/session-runtime-render-context";
import { primarySessionFixture } from "../../mocks/fixtures";
import { SessionRewindDialog } from "../session-rewind-dialog";

const WORKSPACE_ID = primarySessionFixture.workspace_id ?? "ws_alpha";
const SESSION_ID = primarySessionFixture.id;

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function previewFixture(
  overrides: Partial<SessionRewindPreviewResponse> = {}
): SessionRewindPreviewResponse {
  return {
    target_message_id: "msg-003",
    target_prompt_preview: "Add dark-mode token overrides",
    target_attachment_count: 0,
    transcript_epoch: 0,
    generation: 12,
    max_sequence: 148,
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
    checkpoint_head_sha: "a1b2c3d4e5f60718",
    current_head_sha: "a1b2c3d4e5f60718",
    restore_plan_digest: "sha256:plan-digest-001",
    files_to_restore: [
      { path: "web/src/tokens.css", action: "modified", insertions: 12, deletions: 3 },
      { path: "web/src/dark.css", action: "deleted", insertions: 0, deletions: 24 },
    ],
    files_next_cursor: "",
    files_truncated: false,
    total_files_to_restore: 2,
    checkout_root: "/Users/dev/project",
    ...overrides,
  };
}

function rewindResultFixture(
  overrides: Partial<SessionRewindResult["rewind"]> = {}
): SessionRewindResult {
  return {
    session: { ...primarySessionFixture, state: "active" },
    rewind: {
      draft_text: "Add dark-mode token overrides",
      transcript_epoch: 1,
      target_message_id: "msg-003",
      discarded_turns: 2,
      discarded_messages: 4,
      generation: 13,
      max_sequence: 101,
      replayed: false,
      stopped_active_turn: false,
      files_restored: true,
      restore_plan_digest: "sha256:plan-digest-001",
      restored_files: [
        { path: "web/src/tokens.css", action: "modified" },
        { path: "web/src/dark.css", action: "deleted" },
      ],
      ...overrides,
    },
  };
}

function createQueryClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
}

function requestPath(input: RequestInfo | URL): string {
  const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
  return new URL(url, "http://localhost").pathname;
}

async function requestJson(input: RequestInfo | URL, init?: RequestInit): Promise<unknown> {
  if (input instanceof Request) {
    return input.clone().json();
  }
  return typeof init?.body === "string" ? JSON.parse(init.body) : null;
}

describe("SessionRewindDialog [UT-026]", () => {
  beforeEach(() => {
    vi.spyOn(toast, "success").mockReturnValue("toast-success");
    vi.spyOn(toast, "error").mockReturnValue("toast-error");
    vi.spyOn(toast, "message").mockReturnValue("toast-message");
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("renders preview counts, defaults to files when eligible, locks preview fences against cache advance, and invalidates caches on success", async () => {
    const queryClient = createQueryClient();
    const resetRuntime = vi.fn();
    const onOpenChange = vi.fn();
    const submittedBodies: SessionRewindRequest[] = [];

    // Seed transcript cache with newer fences than the preview so we prove submit uses preview fences.
    queryClient.setQueryData(sessionKeys.transcript(WORKSPACE_ID, SESSION_ID), {
      pages: [{ epoch: 9, generation: 99, max_sequence: 999, entries: [], has_older: false, limit: 50, cursor: 999 }],
      pageParams: [undefined],
    });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    vi.spyOn(queryClient, "fetchInfiniteQuery").mockResolvedValue({
      pages: [],
      pageParams: [undefined],
    });

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = requestPath(input);
        if (path.endsWith("/rewind/preview")) {
          return jsonResponse(previewFixture());
        }
        if (path.endsWith(`/sessions/${SESSION_ID}`)) {
          return jsonResponse({ session: primarySessionFixture });
        }
        if (path.endsWith("/rewind")) {
          submittedBodies.push((await requestJson(input, init)) as SessionRewindRequest);
          return jsonResponse(rewindResultFixture());
        }
        return jsonResponse({});
      })
    );

    render(
      <UIProvider>
        <QueryClientProvider client={queryClient}>
          <SessionRuntimeRenderProvider
            resetRuntime={resetRuntime}
            sessionId={SESSION_ID}
            workspaceId={WORKSPACE_ID}
          >
            <SessionRewindDialog
              onOpenChange={onOpenChange}
              open
              profileName={primarySessionFixture.profile_name}
              sessionId={SESSION_ID}
              target={{
                messageId: "msg-003",
                checkpointIndex: 3,
                createdAtLabel: "3m ago",
                promptPreview: "Add dark-mode token overrides",
                attachmentCount: 0,
              }}
              workspaceId={WORKSPACE_ID}
            />
          </SessionRuntimeRenderProvider>
        </QueryClientProvider>
      </UIProvider>
    );

    expect(await screen.findByTestId("rewind-impact-summary")).toHaveTextContent(
      "Discard 2 turns (4 messages) from here onward."
    );
    expect(screen.getByTestId("rewind-mode-files")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("rewind-files-list")).toHaveTextContent("tokens.css");

    fireEvent.click(screen.getByTestId("session-rewind-confirm"));

    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));
    expect(submittedBodies).toHaveLength(1);
    expect(submittedBodies[0]).toMatchObject({
      message_id: "msg-003",
      expected_epoch: 0,
      expected_generation: 12,
      expected_max_sequence: 148,
      restore_files: true,
      expected_restore_plan_digest: "sha256:plan-digest-001",
    });
    expect(resetRuntime).toHaveBeenCalledOnce();
    expect(invalidateSpy).toHaveBeenCalledWith({
      queryKey: sessionKeys.checkpointsRoot(WORKSPACE_ID, SESSION_ID),
    });
    expect(invalidateSpy).toHaveBeenCalledWith({
      queryKey: sessionKeys.rewindPreviewRoot(WORKSPACE_ID, SESSION_ID),
    });
    expect(toast.success).toHaveBeenCalledWith(
      "Rewound 2 turns and restored 2 files",
      expect.objectContaining({
        action: expect.objectContaining({ label: "Copy discarded prompt" }),
      })
    );
  });

  it("blocks file restore while files_truncated is true, pages remaining files, and resets pages on 409 rewind_plan_changed", async () => {
    const queryClient = createQueryClient();
    let previewCalls = 0;

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = requestPath(input);
        if (path.endsWith("/rewind/preview")) {
          const body = (await requestJson(input, init)) as { files_cursor?: string };
          previewCalls += 1;
          if (body.files_cursor === "cursor-page-2") {
            if (previewCalls === 2) {
              return jsonResponse(
                {
                  error: "Workspace files changed since the preview.",
                  code: "rewind_plan_changed",
                  details: { refresh_preview: "true" },
                },
                409
              );
            }
            return jsonResponse(
              previewFixture({
                files_to_restore: [{ path: "web/src/page-2.ts", action: "created" }],
                files_next_cursor: "",
                files_truncated: false,
                total_files_to_restore: 3,
              })
            );
          }
          return jsonResponse(
            previewFixture({
              files_to_restore: [
                { path: "web/src/a.ts", action: "modified" },
                { path: "web/src/b.ts", action: "deleted" },
              ],
              files_next_cursor: "cursor-page-2",
              files_truncated: true,
              total_files_to_restore: 3,
            })
          );
        }
        return jsonResponse({});
      })
    );

    render(
      <UIProvider>
        <QueryClientProvider client={queryClient}>
          <SessionRewindDialog
            onOpenChange={vi.fn()}
            open
            sessionId={SESSION_ID}
            target={{
              messageId: "msg-003",
              checkpointIndex: 3,
              createdAtLabel: "2m ago",
              promptPreview: "Large refactor",
              attachmentCount: 0,
            }}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    const loadRemaining = await screen.findByTestId("rewind-load-remaining-files");
    expect(screen.getByTestId("session-rewind-confirm")).toBeDisabled();

    // First pagination attempt hits 409 rewind_plan_changed: resets pages and refetches page 1.
    fireEvent.click(loadRemaining);
    expect(await screen.findByTestId("rewind-error-alert")).toHaveTextContent(
      "Workspace files changed since the preview"
    );
    expect(screen.getByTestId("session-rewind-confirm")).toBeDisabled();

    // Second pagination attempt completes and unlocks confirmation.
    fireEvent.click(screen.getByTestId("rewind-load-remaining-files"));
    await waitFor(() =>
      expect(screen.getByTestId("rewind-files-list")).toHaveTextContent("page-2.ts")
    );
    expect(screen.getByTestId("session-rewind-confirm")).toBeEnabled();
  });

  it.each([
    { label: "408 timeout", status: 408, body: { error: "Request timed out", code: "timeout" } },
    { label: "429 rate limit", status: 429, body: { error: "Too many requests" } },
    {
      label: "500 restore failure without rolled_back=true",
      status: 500,
      body: {
        error: "Could not restore workspace files.",
        code: "rewind_file_restore_failed",
        details: { rolled_back: "false" },
      },
    },
  ])(
    "preserves the exact immutable attempt and locks mode switching on ambiguous $label",
    async ({ status, body }) => {
      const queryClient = createQueryClient();
      const submittedBodies: SessionRewindRequest[] = [];
      let failOnce = true;

      vi.spyOn(queryClient, "fetchInfiniteQuery").mockResolvedValue({
        pages: [],
        pageParams: [undefined],
      });
      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
          const path = requestPath(input);
          if (path.endsWith("/rewind/preview")) return jsonResponse(previewFixture());
          if (path.endsWith(`/sessions/${SESSION_ID}`)) {
            return jsonResponse({ session: primarySessionFixture });
          }
          if (path.endsWith("/rewind")) {
            submittedBodies.push((await requestJson(input, init)) as SessionRewindRequest);
            if (failOnce) {
              failOnce = false;
              return jsonResponse(body, status);
            }
            return jsonResponse(rewindResultFixture());
          }
          return jsonResponse({});
        })
      );

      render(
        <UIProvider>
          <QueryClientProvider client={queryClient}>
            <SessionRewindDialog
              onOpenChange={vi.fn()}
              open
              sessionId={SESSION_ID}
              target={{
                messageId: "msg-003",
                promptPreview: "Add dark-mode token overrides",
                attachmentCount: 0,
              }}
              workspaceId={WORKSPACE_ID}
            />
          </QueryClientProvider>
        </UIProvider>
      );

      await screen.findByTestId("rewind-impact-summary");
      fireEvent.click(screen.getByTestId("session-rewind-confirm"));

      await screen.findByTestId("rewind-error-alert");
      expect(screen.getByTestId("rewind-mode-conversation")).toBeDisabled();
      expect(screen.getByTestId("rewind-mode-files")).toBeDisabled();

      fireEvent.click(screen.getByTestId("rewind-retry-attempt"));
      await waitFor(() => expect(submittedBodies).toHaveLength(2));
      expect(submittedBodies[1]).toEqual(submittedBodies[0]);
    }
  );

  it("unlocks mode switching and mints a new idempotency key after rewind_file_restore_failed with rolled_back=true", async () => {
    const queryClient = createQueryClient();
    const submittedBodies: SessionRewindRequest[] = [];
    let attempt = 0;

    vi.spyOn(queryClient, "fetchInfiniteQuery").mockResolvedValue({
      pages: [],
      pageParams: [undefined],
    });
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = requestPath(input);
        if (path.endsWith("/rewind/preview")) return jsonResponse(previewFixture());
        if (path.endsWith(`/sessions/${SESSION_ID}`)) {
          return jsonResponse({ session: primarySessionFixture });
        }
        if (path.endsWith("/rewind")) {
          submittedBodies.push((await requestJson(input, init)) as SessionRewindRequest);
          attempt += 1;
          if (attempt === 1) {
            return jsonResponse(
              {
                error: "Could not restore workspace files. No conversation changes were committed.",
                code: "rewind_file_restore_failed",
                details: { rolled_back: "true" },
              },
              500
            );
          }
          return jsonResponse(
            rewindResultFixture({ files_restored: false, restored_files: [], draft_text: "" })
          );
        }
        return jsonResponse({});
      })
    );

    render(
      <UIProvider>
        <QueryClientProvider client={queryClient}>
          <SessionRewindDialog
            onOpenChange={vi.fn()}
            open
            sessionId={SESSION_ID}
            target={{
              messageId: "msg-003",
              promptPreview: "",
              attachmentCount: 1,
            }}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    await screen.findByTestId("rewind-impact-summary");
    fireEvent.click(screen.getByTestId("session-rewind-confirm"));

    await screen.findByTestId("rewind-error-alert");
    fireEvent.click(screen.getByTestId("rewind-switch-conversation-only"));
    fireEvent.click(screen.getByTestId("session-rewind-confirm"));

    await waitFor(() => expect(submittedBodies).toHaveLength(2));
    expect(submittedBodies[1]!.restore_files).toBe(false);
    expect(submittedBodies[1]!.idempotency_key).not.toBe(submittedBodies[0]!.idempotency_key);
    // Empty draft_text omits Copy discarded prompt action (`US-007.EC-2`).
    expect(toast.success).toHaveBeenCalledWith("Rewound 2 turns", {});
  });

  it("distinguishes 404 session_not_found from 404 rewind_target_not_found", async () => {
    const queryClient = createQueryClient();
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          { error: "Checkpoint message not found in this session.", code: "rewind_target_not_found" },
          404
        )
      )
    );

    const { unmount } = render(
      <UIProvider>
        <QueryClientProvider client={queryClient}>
          <SessionRewindDialog
            onOpenChange={vi.fn()}
            open
            sessionId={SESSION_ID}
            target={{ messageId: "msg-gone", promptPreview: "Missing", attachmentCount: 0 }}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    expect(await screen.findByTestId("rewind-error-alert")).toHaveTextContent(
      "Checkpoint no longer available"
    );
    unmount();

    const queryClient2 = createQueryClient();
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => jsonResponse({ error: "Session not found.", code: "session_not_found" }, 404))
    );

    render(
      <UIProvider>
        <QueryClientProvider client={queryClient2}>
          <SessionRewindDialog
            onOpenChange={vi.fn()}
            open
            sessionId={SESSION_ID}
            target={{ messageId: "msg-gone", promptPreview: "Missing", attachmentCount: 0 }}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    expect(await screen.findByTestId("rewind-error-alert")).toHaveTextContent("Session not found");
    expect(screen.queryByTestId("rewind-refresh-preview")).not.toBeInTheDocument();
  });

  it("renders generic shared-checkout copy on has_hidden_conflicts and supports Stop and rewind & checkout recovery", async () => {
    const queryClient = createQueryClient();
    const recoverPayloads: unknown[] = [];

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = requestPath(input);
        if (path.endsWith("/rewind/preview")) {
          return jsonResponse(
            previewFixture({
              active_turn_running: true,
              active_turn_id: "turn-live-9",
              has_open_decision: true,
              file_restore_eligible: false,
              file_restore_ineligible_reason: "shared_workspace",
              has_hidden_conflicts: true,
              conflicting_sessions: [],
              files_to_restore: [],
              total_files_to_restore: 0,
            })
          );
        }
        if (path.endsWith("/checkpoints/recover")) {
          recoverPayloads.push(await requestJson(input, init));
          return jsonResponse({ recovered: true, checkout_root: "/Users/dev/project", unpinned_refs: 1 });
        }
        if (path.endsWith(`/sessions/${SESSION_ID}`)) {
          return jsonResponse({ session: primarySessionFixture });
        }
        if (path.endsWith("/rewind")) {
          return jsonResponse(
            {
              error: "A previous file restore did not finish recovering.",
              code: "rewind_recovery_incomplete",
            },
            409
          );
        }
        return jsonResponse({});
      })
    );

    render(
      <UIProvider>
        <QueryClientProvider client={queryClient}>
          <SessionRewindDialog
            onOpenChange={vi.fn()}
            open
            sessionId={SESSION_ID}
            target={{ messageId: "msg-003", promptPreview: "Stop me", attachmentCount: 0 }}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    expect(await screen.findByTestId("rewind-file-ineligible-alert")).toHaveTextContent(
      "File restore isn't available here. Another session shares this checkout. You can still rewind the conversation."
    );
    expect(screen.getByTestId("rewind-stop-notice")).toHaveTextContent(
      "The current turn will stop before rewinding."
    );
    expect(screen.getByTestId("session-rewind-confirm")).toHaveTextContent("Stop and rewind");

    fireEvent.click(screen.getByTestId("session-rewind-confirm"));
    const recoverBtn = await screen.findByTestId("rewind-recover-checkout");
    fireEvent.click(recoverBtn);

    await waitFor(() =>
      expect(recoverPayloads).toEqual([{ checkout_root: "/Users/dev/project", acknowledge: true }])
    );
  });
});
