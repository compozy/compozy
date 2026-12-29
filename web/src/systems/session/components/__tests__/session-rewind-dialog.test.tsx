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
import { LocaleProvider } from "@compozy/i18n/react";
import { toast, UIProvider } from "@compozy/ui";
import { useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type {
  SessionRewindPreviewResponse,
  SessionRewindRequest,
  SessionRewindResult,
} from "../../adapters/session-rewind-api";
import { sessionKeys } from "../../lib/query-keys";
import { SessionRuntimeRenderProvider } from "../../lib/session-runtime-render-context";
import { primarySessionFixture } from "../../mocks/fixtures";
import { SessionRewindDialog, type UnresolvedRewindAttempt } from "../session-rewind-dialog";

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

const activeQueryClients: QueryClient[] = [];

function createQueryClient() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  activeQueryClients.push(client);
  return client;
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
    for (const client of activeQueryClients.splice(0)) {
      void client.cancelQueries();
      client.clear();
    }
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
      pages: [
        {
          epoch: 9,
          generation: 99,
          max_sequence: 999,
          entries: [],
          has_older: false,
          limit: 50,
          cursor: 999,
        },
      ],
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
    expect(screen.queryByTestId("rewind-stop-notice")).not.toBeInTheDocument();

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
    let planChanged = false;
    let freshPage1Fetched = false;
    const requestedCursors: Array<string | undefined> = [];

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = requestPath(input);
        if (path.endsWith("/rewind/preview")) {
          const body = (await requestJson(input, init)) as { files_cursor?: string };
          requestedCursors.push(body.files_cursor);
          // Stale cursor-page-2 must always be rejected even after plan change.
          if (body.files_cursor === "cursor-page-2") {
            planChanged = true;
            return jsonResponse(
              {
                error: "Workspace files changed since the preview.",
                code: "rewind_plan_changed",
                details: { refresh_preview: "true" },
              },
              409
            );
          }
          if (body.files_cursor === "cursor-page-2-fresh") {
            if (!freshPage1Fetched) {
              return jsonResponse(
                {
                  error: "Workspace files changed since the preview.",
                  code: "rewind_plan_changed",
                },
                409
              );
            }
            return jsonResponse(
              previewFixture({
                restore_plan_digest: "sha256:plan-digest-002",
                files_to_restore: [{ path: "web/src/page-2.ts", action: "created" }],
                files_next_cursor: "",
                files_truncated: false,
                total_files_to_restore: 3,
              })
            );
          }
          if (planChanged) {
            freshPage1Fetched = true;
            return jsonResponse(
              previewFixture({
                restore_plan_digest: "sha256:plan-digest-002",
                files_to_restore: [
                  { path: "web/src/a.ts", action: "modified" },
                  { path: "web/src/b-updated.ts", action: "deleted" },
                ],
                files_next_cursor: "cursor-page-2-fresh",
                files_truncated: true,
                total_files_to_restore: 3,
              })
            );
          }
          return jsonResponse(
            previewFixture({
              restore_plan_digest: "sha256:plan-digest-001",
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

    // First pagination attempt hits 409 rewind_plan_changed: resets pages and refetches page 1 without a cursor.
    fireEvent.click(loadRemaining);
    expect(await screen.findByTestId("rewind-error-alert")).toHaveTextContent(
      "Project files changed since the preview"
    );
    await waitFor(() =>
      expect(screen.getByTestId("rewind-files-list")).toHaveTextContent("b-updated.ts")
    );
    expect(freshPage1Fetched).toBe(true);
    expect(screen.getByTestId("session-rewind-confirm")).toBeDisabled();

    // Second pagination attempt uses the fresh cursor from the refetched page 1 and unlocks confirmation.
    fireEvent.click(screen.getByTestId("rewind-load-remaining-files"));
    await waitFor(() =>
      expect(screen.getByTestId("rewind-files-list")).toHaveTextContent("page-2.ts")
    );
    expect(requestedCursors).toEqual([
      undefined,
      "cursor-page-2",
      undefined,
      "cursor-page-2-fresh",
    ]);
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
          {
            error: "Checkpoint message not found in this session.",
            code: "rewind_target_not_found",
          },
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
      vi.fn(async () =>
        jsonResponse({ error: "Session not found.", code: "session_not_found" }, 404)
      )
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

  it("warns about open requests between turns without requiring a turn stop", async () => {
    const queryClient = createQueryClient();
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => jsonResponse(previewFixture({ has_open_decision: true })))
    );
    const view = (locale: "en" | "pt-BR") => (
      <UIProvider>
        <LocaleProvider locale={locale}>
          <QueryClientProvider client={queryClient}>
            <SessionRewindDialog
              onOpenChange={vi.fn()}
              open
              sessionId={SESSION_ID}
              target={{ messageId: "msg-003", promptPreview: "Update tokens", attachmentCount: 0 }}
              workspaceId={WORKSPACE_ID}
            />
          </QueryClientProvider>
        </LocaleProvider>
      </UIProvider>
    );
    const { rerender } = render(view("en"));
    const notice = await screen.findByTestId("rewind-stop-notice");
    expect(notice).toHaveTextContent("The session will stop before rewinding.");
    expect(notice).toHaveTextContent("password requests");
    expect(notice).toHaveTextContent("ends any password access");
    expect(notice).not.toHaveTextContent("current turn");
    const confirm = screen.getByTestId("session-rewind-confirm");
    expect(confirm).toBeEnabled();
    expect(confirm).toHaveTextContent(/^Rewind$/);

    rerender(view("pt-BR"));
    expect(notice).toHaveTextContent("A sessão vai parar antes de voltar a este ponto.");
    expect(notice).toHaveTextContent("cancela os pedidos pendentes, inclusive os de senha");
    expect(notice).toHaveTextContent("encerra o acesso às senhas");
    expect(notice).not.toHaveTextContent("turno atual");
    expect(confirm).toHaveTextContent(/^Voltar a este ponto$/);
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
          return jsonResponse({
            recovered: true,
            checkout_root: "/Users/dev/project",
            unpinned_refs: 1,
            acknowledged_records: 1,
            pending_cleanup_refs: 0,
          });
        }
        if (path.endsWith(`/sessions/${SESSION_ID}`)) {
          return jsonResponse({ session: primarySessionFixture });
        }
        if (path.endsWith("/rewind")) {
          return jsonResponse(
            {
              error: "A previous file restore did not finish recovering.",
              code: "rewind_recovery_incomplete",
              details: {
                recovery_checkout_root: "/Users/dev/project",
                recovery_token: "sha256:rec-tok-submit",
              },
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
    expect(screen.getByTestId("rewind-stop-notice")).toHaveTextContent("cancels pending requests");
    expect(screen.getByTestId("session-rewind-confirm")).toHaveTextContent("Stop and rewind");

    fireEvent.click(screen.getByTestId("session-rewind-confirm"));
    const recoveryPanel = await screen.findByTestId("rewind-recovery-panel");
    expect(recoveryPanel).toHaveTextContent("/Users/dev/project");
    expect(recoveryPanel).toHaveTextContent(
      "clears the recovery block and attempts to release the safety pin"
    );
    const recoverBtn = screen.getByTestId("rewind-recover-checkout");
    expect(recoverBtn).toBeDisabled();
    fireEvent.click(screen.getByTestId("rewind-recovery-acknowledge-checkbox"));
    expect(recoverBtn).toBeEnabled();
    fireEvent.click(recoverBtn);

    await waitFor(() =>
      expect(recoverPayloads).toEqual([
        {
          checkout_root: "/Users/dev/project",
          acknowledge: true,
          recovery_token: "sha256:rec-tok-submit",
        },
      ])
    );
  });

  // CR-004: same-count substitution beyond page one during refetch must discard stale page-2 files
  // and block confirmation until the refreshed plan's full file list is loaded.
  it("CR-004: invalidates loaded file pages on same-count plan substitution during refetch", async () => {
    const queryClient = createQueryClient();
    const submittedBodies: SessionRewindRequest[] = [];
    let planVersion: "A" | "B" = "A";

    vi.spyOn(queryClient, "fetchInfiniteQuery").mockResolvedValue({
      pages: [],
      pageParams: [undefined],
    });
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = requestPath(input);
        if (path.endsWith("/rewind/preview")) {
          const body = (await requestJson(input, init)) as { files_cursor?: string };
          if (planVersion === "A") {
            if (body.files_cursor === "cur-a-2") {
              return jsonResponse(
                previewFixture({
                  restore_plan_digest: "sha256:plan-a",
                  files_to_restore: [{ path: "src/plan-a-last.ts", action: "deleted" }],
                  files_next_cursor: "",
                  files_truncated: false,
                  total_files_to_restore: 3,
                })
              );
            }
            return jsonResponse(
              previewFixture({
                restore_plan_digest: "sha256:plan-a",
                files_to_restore: [
                  { path: "src/shared-1.ts", action: "modified" },
                  { path: "src/shared-2.ts", action: "modified" },
                ],
                files_next_cursor: "cur-a-2",
                files_truncated: true,
                total_files_to_restore: 3,
              })
            );
          }
          if (body.files_cursor === "cur-b-2") {
            return jsonResponse(
              previewFixture({
                restore_plan_digest: "sha256:plan-b",
                files_to_restore: [{ path: "src/plan-b-secret-delete.ts", action: "deleted" }],
                files_next_cursor: "",
                files_truncated: false,
                total_files_to_restore: 3,
              })
            );
          }
          return jsonResponse(
            previewFixture({
              restore_plan_digest: "sha256:plan-b",
              files_to_restore: [
                { path: "src/shared-1.ts", action: "modified" },
                { path: "src/shared-2.ts", action: "modified" },
              ],
              files_next_cursor: "cur-b-2",
              files_truncated: true,
              total_files_to_restore: 3,
            })
          );
        }
        if (path.endsWith(`/sessions/${SESSION_ID}`)) {
          return jsonResponse({ session: primarySessionFixture });
        }
        if (path.endsWith("/rewind")) {
          submittedBodies.push((await requestJson(input, init)) as SessionRewindRequest);
          return jsonResponse(rewindResultFixture({ restore_plan_digest: "sha256:plan-b" }));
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
            target={{ messageId: "msg-003", promptPreview: "Paged plan", attachmentCount: 0 }}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    // Load all files for Plan A (3/3).
    fireEvent.click(await screen.findByTestId("rewind-load-remaining-files"));
    expect(await screen.findByTestId("rewind-files-list")).toHaveTextContent("plan-a-last.ts");
    expect(screen.getByTestId("session-rewind-confirm")).toBeEnabled();

    // Background refetch substitutes Plan B (same count 3, different digest, different last file).
    planVersion = "B";
    await queryClient.refetchQueries({
      queryKey: sessionKeys.rewindPreviewRoot(WORKSPACE_ID, SESSION_ID),
    });

    // Plan A's extra page is gone and Confirm is blocked again until Plan B's page 2 is loaded.
    await waitFor(() => expect(screen.getByTestId("session-rewind-confirm")).toBeDisabled());
    expect(screen.getByTestId("rewind-files-list")).not.toHaveTextContent("plan-a-last.ts");

    fireEvent.click(screen.getByTestId("rewind-load-remaining-files"));
    expect(await screen.findByTestId("rewind-files-list")).toHaveTextContent(
      "plan-b-secret-delete.ts"
    );
    expect(screen.getByTestId("session-rewind-confirm")).toBeEnabled();

    fireEvent.click(screen.getByTestId("session-rewind-confirm"));
    await waitFor(() => expect(submittedBodies).toHaveLength(1));
    expect(submittedBodies[0]!.expected_restore_plan_digest).toBe("sha256:plan-b");
  });

  // CR-003 & CR-005: 503 carrying an allowlisted refusal code stays ambiguous; closing and
  // reopening the dialog preserves the exact locked request & idempotency_key until resolved.
  it("CR-003 & CR-005: preserves unresolved attempt across close/reopen and on 503 with allowlisted code", async () => {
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
                error: "Transient upstream failure",
                code: "rewind_fence_conflict",
              },
              503
            );
          }
          return jsonResponse(rewindResultFixture());
        }
        return jsonResponse({});
      })
    );

    function SessionOwnerHarness() {
      const [open, setOpen] = useState(true);
      const [unresolved, setUnresolved] = useState<UnresolvedRewindAttempt | null>(null);
      return (
        <>
          <button data-testid="reopen-rewind" onClick={() => setOpen(true)} type="button">
            Reopen
          </button>
          {open ? (
            <SessionRewindDialog
              onOpenChange={setOpen}
              onUnresolvedAttemptChange={setUnresolved}
              open
              sessionId={SESSION_ID}
              target={{ messageId: "msg-003", promptPreview: "Retry me", attachmentCount: 0 }}
              unresolvedAttempt={unresolved}
              workspaceId={WORKSPACE_ID}
            />
          ) : null}
        </>
      );
    }

    render(
      <UIProvider>
        <QueryClientProvider client={queryClient}>
          <SessionOwnerHarness />
        </QueryClientProvider>
      </UIProvider>
    );

    await screen.findByTestId("rewind-impact-summary");
    fireEvent.click(screen.getByTestId("session-rewind-confirm"));

    expect(await screen.findByTestId("rewind-error-alert")).toHaveTextContent(
      "Rewind outcome unconfirmed"
    );
    expect(screen.getByTestId("rewind-mode-conversation")).toBeDisabled();

    // Close the dialog (unmounting it) and reopen it: the locked attempt and Try again must survive.
    fireEvent.click(screen.getByTestId("session-rewind-cancel"));
    await waitFor(() =>
      expect(screen.queryByTestId("session-rewind-dialog")).not.toBeInTheDocument()
    );
    fireEvent.click(screen.getByTestId("reopen-rewind"));

    expect(await screen.findByTestId("rewind-retry-attempt")).toBeVisible();
    expect(screen.getByTestId("rewind-mode-conversation")).toBeDisabled();

    fireEvent.click(screen.getByTestId("rewind-retry-attempt"));
    await waitFor(() => expect(submittedBodies).toHaveLength(2));
    expect(submittedBodies[1]).toEqual(submittedBodies[0]);
  });

  // CR-006: fresh preview recovery_incomplete uses ONLY the daemon's explicit recovery_checkout_root
  // (never guessing checkout_root or session.working_dir), surfaces pending_cleanup_refs, and shows
  // CLI guidance when recovery_checkout_root is omitted (nested/nonterminal/foreign).
  it("CR-006: uses only daemon recovery_checkout_root on fresh preview, surfaces pending cleanup, and never guesses when omitted", async () => {
    const queryClient = createQueryClient();
    const recoverPayloads: unknown[] = [];
    let releaseRecover!: () => void;
    const holdRecover = new Promise<void>(resolve => {
      releaseRecover = resolve;
    });

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = requestPath(input);
        if (path.endsWith("/rewind/preview")) {
          return jsonResponse(
            previewFixture({
              file_restore_eligible: false,
              file_restore_ineligible_reason: "recovery_incomplete",
              files_to_restore: [],
              total_files_to_restore: 0,
              checkout_root: "/repo/parent-should-not-be-used",
              recovery_checkout_root: "/repo/wt",
              recovery_token: "sha256:rec-tok-preview",
            })
          );
        }
        if (path.endsWith("/checkpoints/recover")) {
          recoverPayloads.push(await requestJson(input, init));
          await holdRecover;
          return jsonResponse({
            recovered: true,
            checkout_root: "/repo/wt",
            unpinned_refs: 0,
            acknowledged_records: 1,
            acknowledged_recovery_ids: ["rec-01"],
            pending_cleanup_refs: 1,
          });
        }
        return jsonResponse({});
      })
    );

    const { unmount } = render(
      <UIProvider>
        <QueryClientProvider client={queryClient}>
          <SessionRewindDialog
            onOpenChange={vi.fn()}
            open
            sessionId={SESSION_ID}
            target={{
              messageId: "msg-003",
              promptPreview: "Recovery",
              attachmentCount: 0,
              checkoutRoot: "/repo/target-should-not-be-used",
            }}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    expect(await screen.findByTestId("rewind-recovery-checkout-root")).toHaveTextContent(
      "/repo/wt"
    );
    expect(screen.getByTestId("rewind-recover-checkout")).toBeDisabled();
    fireEvent.click(screen.getByTestId("rewind-recovery-acknowledge-checkbox"));
    fireEvent.click(screen.getByTestId("rewind-recover-checkout"));

    // While recovery is in flight, concurrent rewind confirmation is disabled (`CR-005`).
    await waitFor(() => expect(screen.getByTestId("session-rewind-confirm")).toBeDisabled());
    expect(screen.getByTestId("session-rewind-cancel")).toBeDisabled();

    releaseRecover();
    await waitFor(() =>
      expect(recoverPayloads).toEqual([
        {
          checkout_root: "/repo/wt",
          acknowledge: true,
          recovery_token: "sha256:rec-tok-preview",
        },
      ])
    );
    await waitFor(() =>
      expect(toast.success).toHaveBeenCalledWith(
        "Checkout recovery acknowledged (1 safety ref pending cleanup)"
      )
    );
    unmount();

    // When daemon omits recovery_checkout_root (nested/foreign/nonterminal), never guess checkout_root.
    const queryClient2 = createQueryClient();
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          previewFixture({
            file_restore_eligible: false,
            file_restore_ineligible_reason: "recovery_incomplete",
            files_to_restore: [],
            total_files_to_restore: 0,
            checkout_root: "/repo",
          })
        )
      )
    );
    render(
      <UIProvider>
        <QueryClientProvider client={queryClient2}>
          <SessionRewindDialog
            onOpenChange={vi.fn()}
            open
            sessionId={SESSION_ID}
            target={{
              messageId: "msg-003",
              promptPreview: "Recovery CLI",
              attachmentCount: 0,
              checkoutRoot: "/repo",
            }}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    expect(await screen.findByTestId("rewind-recovery-cli-guidance")).toHaveTextContent(
      `compozy session checkpoints recover --workspace ${WORKSPACE_ID}`
    );
    expect(screen.getByTestId("rewind-recovery-cli-guidance")).toHaveTextContent(
      "--recovery-token <token>"
    );
    expect(screen.queryByTestId("rewind-recover-checkout")).not.toBeInTheDocument();
  });

  // ARCH-2: when recovery_checkout_root is present but recovery_token is missing, fall back to
  // CLI guidance with --recovery-token instead of enabling UI acknowledgment.
  it("ARCH-2: requires both recovery_checkout_root and recovery_token before enabling UI recovery", async () => {
    const queryClient = createQueryClient();
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          previewFixture({
            file_restore_eligible: false,
            file_restore_ineligible_reason: "recovery_incomplete",
            files_to_restore: [],
            total_files_to_restore: 0,
            recovery_checkout_root: "/repo/wt",
          })
        )
      )
    );

    render(
      <UIProvider>
        <QueryClientProvider client={queryClient}>
          <SessionRewindDialog
            onOpenChange={vi.fn()}
            open
            sessionId={SESSION_ID}
            target={{ messageId: "msg-003", promptPreview: "Missing token", attachmentCount: 0 }}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    const cliGuidance = await screen.findByTestId("rewind-recovery-cli-guidance");
    expect(cliGuidance).toHaveTextContent("--recovery-token <token>");
    expect(screen.queryByTestId("rewind-recover-checkout")).not.toBeInTheDocument();
  });

  // CR-006 (Round 3): preserve trailing whitespace in recovery_checkout_root on BOTH preview and
  // 409 error details so sibling paths like "/work/repo " vs "/work/repo" never collapse.
  it("CR-006: preserves exact trailing whitespace in recovery_checkout_root on preview and 409 submit errors", async () => {
    const spaceSuffixedRoot = "/work/repo ";
    const trimmedSiblingRoot = "/work/repo";
    const previewRecoverPayloads: unknown[] = [];

    const queryClient1 = createQueryClient();
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = requestPath(input);
        if (path.endsWith("/rewind/preview")) {
          return jsonResponse(
            previewFixture({
              file_restore_eligible: false,
              file_restore_ineligible_reason: "recovery_incomplete",
              files_to_restore: [],
              total_files_to_restore: 0,
              checkout_root: trimmedSiblingRoot,
              recovery_checkout_root: spaceSuffixedRoot,
              recovery_token: "sha256:rec-tok-space-preview",
            })
          );
        }
        if (path.endsWith("/checkpoints/recover")) {
          previewRecoverPayloads.push(await requestJson(input, init));
          return jsonResponse({
            recovered: true,
            checkout_root: spaceSuffixedRoot,
            unpinned_refs: 1,
            acknowledged_records: 1,
            pending_cleanup_refs: 0,
          });
        }
        return jsonResponse({});
      })
    );

    const { unmount } = render(
      <UIProvider>
        <QueryClientProvider client={queryClient1}>
          <SessionRewindDialog
            onOpenChange={vi.fn()}
            open
            sessionId={SESSION_ID}
            target={{
              messageId: "msg-003",
              promptPreview: "Space path preview",
              attachmentCount: 0,
            }}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    const previewCode = await screen.findByTestId("rewind-recovery-checkout-root");
    expect(previewCode.textContent).toBe(spaceSuffixedRoot);
    expect(screen.getByTestId("rewind-recovery-whitespace-hint")).toBeVisible();
    fireEvent.click(screen.getByTestId("rewind-recovery-acknowledge-checkbox"));
    fireEvent.click(screen.getByTestId("rewind-recover-checkout"));
    await waitFor(() =>
      expect(previewRecoverPayloads).toEqual([
        {
          checkout_root: spaceSuffixedRoot,
          acknowledge: true,
          recovery_token: "sha256:rec-tok-space-preview",
        },
      ])
    );
    expect(previewRecoverPayloads).not.toEqual([
      {
        checkout_root: trimmedSiblingRoot,
        acknowledge: true,
        recovery_token: "sha256:rec-tok-space-preview",
      },
    ]);
    unmount();

    // Also verify 409 rewind_recovery_incomplete error details preserve "/work/repo " verbatim.
    const submitRecoverPayloads: unknown[] = [];
    const queryClient2 = createQueryClient();
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = requestPath(input);
        if (path.endsWith("/rewind/preview")) {
          return jsonResponse(previewFixture({ checkout_root: trimmedSiblingRoot }));
        }
        if (path.endsWith(`/sessions/${SESSION_ID}`)) {
          return jsonResponse({ session: primarySessionFixture });
        }
        if (path.endsWith("/rewind")) {
          return jsonResponse(
            {
              error: "A previous file restore did not finish recovering.",
              code: "rewind_recovery_incomplete",
              details: {
                recovery_checkout_root: spaceSuffixedRoot,
                recovery_token: "sha256:rec-tok-space-409",
              },
            },
            409
          );
        }
        if (path.endsWith("/checkpoints/recover")) {
          submitRecoverPayloads.push(await requestJson(input, init));
          return jsonResponse({
            recovered: true,
            checkout_root: spaceSuffixedRoot,
            unpinned_refs: 1,
            acknowledged_records: 1,
            pending_cleanup_refs: 0,
          });
        }
        return jsonResponse({});
      })
    );

    render(
      <UIProvider>
        <QueryClientProvider client={queryClient2}>
          <SessionRewindDialog
            onOpenChange={vi.fn()}
            open
            sessionId={SESSION_ID}
            target={{ messageId: "msg-003", promptPreview: "Space path 409", attachmentCount: 0 }}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    await screen.findByTestId("rewind-impact-summary");
    fireEvent.click(screen.getByTestId("session-rewind-confirm"));

    const errorCode = await screen.findByTestId("rewind-recovery-checkout-root");
    expect(errorCode.textContent).toBe(spaceSuffixedRoot);
    expect(screen.getByTestId("rewind-recovery-whitespace-hint")).toBeVisible();
    fireEvent.click(screen.getByTestId("rewind-recovery-acknowledge-checkbox"));
    fireEvent.click(screen.getByTestId("rewind-recover-checkout"));
    await waitFor(() =>
      expect(submitRecoverPayloads).toEqual([
        {
          checkout_root: spaceSuffixedRoot,
          acknowledge: true,
          recovery_token: "sha256:rec-tok-space-409",
        },
      ])
    );
    expect(submitRecoverPayloads).not.toEqual([
      {
        checkout_root: trimmedSiblingRoot,
        acknowledge: true,
        recovery_token: "sha256:rec-tok-space-409",
      },
    ]);
  });

  // CR-005 (Round 2): a lost rewind response on a recovery_incomplete preview disables checkout
  // acknowledgment so recovery cannot discard the locked attempt, and exact retry succeeds.
  it("CR-005: disables checkout recovery while an unresolved rewind attempt is locked and retries unchanged", async () => {
    const queryClient = createQueryClient();
    const submittedBodies: SessionRewindRequest[] = [];
    const recoverCalls = vi.fn();
    let attempt = 0;

    vi.spyOn(queryClient, "fetchInfiniteQuery").mockResolvedValue({
      pages: [],
      pageParams: [undefined],
    });
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = requestPath(input);
        if (path.endsWith("/rewind/preview")) {
          return jsonResponse(
            previewFixture({
              file_restore_eligible: false,
              file_restore_ineligible_reason: "recovery_incomplete",
              files_to_restore: [],
              total_files_to_restore: 0,
              recovery_checkout_root: "/repo/wt",
              recovery_token: "sha256:rec-tok-locked",
            })
          );
        }
        if (path.endsWith("/checkpoints/recover")) {
          recoverCalls();
          return jsonResponse({ recovered: true, checkout_root: "/repo/wt", unpinned_refs: 1 });
        }
        if (path.endsWith(`/sessions/${SESSION_ID}`)) {
          return jsonResponse({ session: primarySessionFixture });
        }
        if (path.endsWith("/rewind")) {
          submittedBodies.push((await requestJson(input, init)) as SessionRewindRequest);
          attempt += 1;
          if (attempt === 1) {
            return jsonResponse(
              {
                error: "Could not confirm rewind receipt.",
                code: "rewind_outcome_unknown",
                details: { retryable: "true" },
              },
              503
            );
          }
          return jsonResponse(rewindResultFixture({ files_restored: false, restored_files: [] }));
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
            target={{ messageId: "msg-003", promptPreview: "Locked recovery", attachmentCount: 0 }}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    await screen.findByTestId("rewind-recovery-checkout-root");
    fireEvent.click(screen.getByTestId("session-rewind-confirm"));

    expect(await screen.findByTestId("rewind-error-alert")).toHaveTextContent(
      "Rewind outcome unconfirmed"
    );
    // Recovery controls must be disabled while the rewind attempt is unresolved.
    const acknowledgeCheckbox = screen.getByTestId("rewind-recovery-acknowledge-checkbox");
    expect(acknowledgeCheckbox).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByTestId("rewind-recover-checkout")).toBeDisabled();
    fireEvent.click(acknowledgeCheckbox);
    expect(screen.getByTestId("rewind-recover-checkout")).toBeDisabled();
    fireEvent.click(screen.getByTestId("rewind-recover-checkout"));
    expect(recoverCalls).not.toHaveBeenCalled();

    // Retrying submits the exact original locked request & idempotency_key.
    fireEvent.click(screen.getByTestId("rewind-retry-attempt"));
    await waitFor(() => expect(submittedBodies).toHaveLength(2));
    expect(submittedBodies[1]).toEqual(submittedBodies[0]);
    expect(recoverCalls).not.toHaveBeenCalled();
  });

  // CR-015: daemon ineligible reason strings (`capture_failed`, `disabled`) map to specific copy.
  it.each([
    {
      reason: "capture_failed",
      expected:
        "No file snapshot was saved before this turn. You can still rewind the conversation.",
    },
    {
      reason: "disabled",
      expected:
        "File checkpoints are turned off in settings. You can still rewind the conversation.",
    },
  ])(
    "CR-015: displays specific explanation for daemon reason $reason",
    async ({ reason, expected }) => {
      const queryClient = createQueryClient();
      vi.stubGlobal(
        "fetch",
        vi.fn(async () =>
          jsonResponse(
            previewFixture({
              file_restore_eligible: false,
              file_restore_ineligible_reason: reason,
              files_to_restore: [],
              total_files_to_restore: 0,
            })
          )
        )
      );

      render(
        <UIProvider>
          <QueryClientProvider client={queryClient}>
            <SessionRewindDialog
              onOpenChange={vi.fn()}
              open
              sessionId={SESSION_ID}
              target={{ messageId: "msg-003", promptPreview: "Reason check", attachmentCount: 0 }}
              workspaceId={WORKSPACE_ID}
            />
          </QueryClientProvider>
        </UIProvider>
      );

      expect(await screen.findByTestId("rewind-file-ineligible-alert")).toHaveTextContent(expected);
    }
  );

  // CR-019: awaiting clipboard.writeText reports error with retry on rejection and success only on resolve.
  it("CR-019: awaits clipboard write and shows retryable error when clipboard access is rejected", async () => {
    const queryClient = createQueryClient();
    const writeText = vi
      .fn<(text: string) => Promise<void>>()
      .mockRejectedValueOnce(new Error("Clipboard permission denied"))
      .mockResolvedValueOnce(undefined);
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText },
    });

    vi.spyOn(queryClient, "fetchInfiniteQuery").mockResolvedValue({
      pages: [],
      pageParams: [undefined],
    });
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = requestPath(input);
        if (path.endsWith("/rewind/preview")) return jsonResponse(previewFixture());
        if (path.endsWith(`/sessions/${SESSION_ID}`)) {
          return jsonResponse({ session: primarySessionFixture });
        }
        if (path.endsWith("/rewind")) return jsonResponse(rewindResultFixture());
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

    await waitFor(() => expect(toast.success).toHaveBeenCalled());
    const successOpts = vi.mocked(toast.success).mock.calls[0]?.[1] as {
      action?: { onClick: () => void };
    };
    successOpts.action?.onClick();

    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        "Couldn't copy discarded prompt",
        expect.objectContaining({
          action: expect.objectContaining({ label: "Try again" }),
        })
      )
    );
    expect(toast.message).not.toHaveBeenCalled();

    const retryOpts = vi.mocked(toast.error).mock.calls[0]?.[1] as {
      action?: { onClick: () => void };
    };
    retryOpts.action?.onClick();
    await waitFor(() =>
      expect(toast.message).toHaveBeenCalledWith("Discarded prompt copied", { duration: 2500 })
    );
  });

  it("downgrades selected files mode to conversation when a refreshed preview makes files ineligible", async () => {
    const queryClient = createQueryClient();
    const submittedBodies: SessionRewindRequest[] = [];
    let filesStillEligible = true;

    vi.spyOn(queryClient, "fetchInfiniteQuery").mockResolvedValue({
      pages: [],
      pageParams: [undefined],
    });
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = requestPath(input);
        if (path.endsWith("/rewind/preview")) {
          if (filesStillEligible) {
            return jsonResponse(previewFixture());
          }
          return jsonResponse(
            previewFixture({
              file_restore_eligible: false,
              file_restore_ineligible_reason: "shared_workspace",
              restore_plan_digest: undefined,
              files_to_restore: [],
              total_files_to_restore: 0,
            })
          );
        }
        if (path.endsWith(`/sessions/${SESSION_ID}`)) {
          return jsonResponse({ session: primarySessionFixture });
        }
        if (path.endsWith("/rewind")) {
          submittedBodies.push((await requestJson(input, init)) as SessionRewindRequest);
          return jsonResponse(rewindResultFixture({ files_restored: false, restored_files: [] }));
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
            target={{ messageId: "msg-003", promptPreview: "Mode guard", attachmentCount: 0 }}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    await screen.findByTestId("rewind-impact-summary");
    // Explicitly select conversation then files so selectedMode is stored as "files".
    fireEvent.click(screen.getByTestId("rewind-mode-conversation"));
    fireEvent.click(screen.getByTestId("rewind-mode-files"));
    expect(screen.getByTestId("rewind-mode-files")).toHaveAttribute("aria-pressed", "true");

    // Refetch returns an ineligible preview without restore_plan_digest.
    filesStillEligible = false;
    await queryClient.refetchQueries({
      queryKey: sessionKeys.rewindPreviewRoot(WORKSPACE_ID, SESSION_ID),
    });

    await waitFor(() =>
      expect(screen.getByTestId("rewind-mode-conversation")).toHaveAttribute("aria-pressed", "true")
    );
    expect(screen.getByTestId("rewind-mode-files")).toBeDisabled();
    expect(screen.getByTestId("session-rewind-confirm")).toBeEnabled();

    fireEvent.click(screen.getByTestId("session-rewind-confirm"));
    await waitFor(() => expect(submittedBodies).toHaveLength(1));
    expect(submittedBodies[0]!.restore_files).toBe(false);
    expect(submittedBodies[0]!.expected_restore_plan_digest).toBeUndefined();
  });

  it("treats 404 session_not_found as terminal on fresh submit, but keeps locked state on retry of an ambiguous attempt", async () => {
    const queryClient1 = createQueryClient();
    const onUnresolved1 = vi.fn();

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = requestPath(input);
        if (path.endsWith("/rewind/preview")) return jsonResponse(previewFixture());
        if (path.endsWith(`/sessions/${SESSION_ID}`)) {
          return jsonResponse({ error: "Session not found.", code: "session_not_found" }, 404);
        }
        return jsonResponse({});
      })
    );

    const { unmount } = render(
      <UIProvider>
        <QueryClientProvider client={queryClient1}>
          <SessionRewindDialog
            onOpenChange={vi.fn()}
            onUnresolvedAttemptChange={onUnresolved1}
            open
            sessionId={SESSION_ID}
            target={{ messageId: "msg-003", promptPreview: "Fresh 404", attachmentCount: 0 }}
            unresolvedAttempt={null}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    await screen.findByTestId("rewind-impact-summary");
    fireEvent.click(screen.getByTestId("session-rewind-confirm"));

    expect(await screen.findByTestId("rewind-error-alert")).toHaveTextContent("Session not found");
    expect(screen.queryByTestId("rewind-retry-attempt")).not.toBeInTheDocument();
    expect(onUnresolved1).toHaveBeenCalledWith(null);
    unmount();

    // Now test retry of an already-locked 503 attempt receiving 404 session_not_found.
    const queryClient2 = createQueryClient();
    let rewindCalls = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = requestPath(input);
        if (path.endsWith("/rewind/preview")) return jsonResponse(previewFixture());
        if (path.endsWith(`/sessions/${SESSION_ID}`)) {
          return jsonResponse({ session: primarySessionFixture });
        }
        if (path.endsWith("/rewind")) {
          rewindCalls += 1;
          if (rewindCalls === 1) {
            return jsonResponse({ error: "Upstream unavailable" }, 503);
          }
          return jsonResponse({ error: "Session not found.", code: "session_not_found" }, 404);
        }
        return jsonResponse({});
      })
    );

    render(
      <UIProvider>
        <QueryClientProvider client={queryClient2}>
          <SessionRewindDialog
            onOpenChange={vi.fn()}
            open
            sessionId={SESSION_ID}
            target={{ messageId: "msg-003", promptPreview: "Retry 404", attachmentCount: 0 }}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    await screen.findByTestId("rewind-impact-summary");
    fireEvent.click(screen.getByTestId("session-rewind-confirm"));
    expect(await screen.findByTestId("rewind-retry-attempt")).toBeVisible();

    fireEvent.click(screen.getByTestId("rewind-retry-attempt"));
    await waitFor(() => expect(rewindCalls).toBe(2));
    expect(await screen.findByTestId("rewind-error-alert")).toHaveTextContent(
      "Rewind outcome unconfirmed"
    );
    expect(screen.getByTestId("rewind-retry-attempt")).toBeVisible();
    expect(screen.getByTestId("rewind-mode-conversation")).toBeDisabled();
  });
});
