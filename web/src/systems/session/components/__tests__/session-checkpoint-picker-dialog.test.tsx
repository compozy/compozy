// Suite: SessionCheckpointPickerDialog (S5, UT-027)
// Invariant: searches checkpoints server-side via `q` across pages, resets cursor when `q` changes
// or when `409 checkpoint_cursor_stale` arrives, formats attachment-only checkpoints (`[1 attachment]`),
// renders "Nothing to rewind to yet." when empty, and selects checkpoints cleanly.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { UIProvider } from "@compozy/ui";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { SessionCheckpointsResponse } from "../../adapters/session-rewind-api";
import { primarySessionFixture } from "../../mocks/fixtures";
import { SessionCheckpointPickerDialog } from "../session-checkpoint-picker-dialog";

const WORKSPACE_ID = primarySessionFixture.workspace_id ?? "ws_alpha";
const SESSION_ID = primarySessionFixture.id;

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function checkpointsEnvelope(
  overrides: Partial<SessionCheckpointsResponse> = {}
): SessionCheckpointsResponse {
  return {
    session_id: SESSION_ID,
    transcript_epoch: 0,
    generation: 12,
    max_sequence: 148,
    rewind_eligible: true,
    rewind_ineligible_reason: "",
    file_restore_supported: true,
    file_restore_eligible: true,
    file_restore_ineligible_reason: "",
    has_hidden_conflicts: false,
    conflicting_sessions: [],
    checkpoints: [
      {
        message_id: "msg-004",
        turn_id: "turn-004",
        checkpoint_index: 4,
        sequence: 140,
        created_at: new Date(Date.now() - 60_000).toISOString(),
        prompt_preview: "Update token tests",
        attachment_count: 0,
        file_state: "ready",
        unavailable_reason: "",
        files_changed: 2,
        insertions: 18,
        deletions: 4,
      },
      {
        message_id: "msg-003",
        turn_id: "turn-003",
        checkpoint_index: 3,
        sequence: 102,
        created_at: new Date(Date.now() - 180_000).toISOString(),
        prompt_preview: "",
        attachment_count: 1,
        file_state: "unavailable",
        unavailable_reason: "mid_turn_boundary",
        files_changed: 0,
        insertions: 0,
        deletions: 0,
      },
    ],
    next_cursor: "",
    ...overrides,
  };
}

function createQueryClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
}

describe("SessionCheckpointPickerDialog [UT-027]", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("queries server-side q, displays attachment labels, paginates older checkpoints, and selects a target", async () => {
    const queryClient = createQueryClient();
    const onSelect = vi.fn();
    const seenUrls: string[] = [];

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = new URL(
          typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
          "http://localhost"
        );
        seenUrls.push(`${url.pathname}${url.search}`);
        const q = url.searchParams.get("q") ?? "";
        const cursor = url.searchParams.get("cursor") ?? "";
        if (q === "migration") {
          return jsonResponse(
            checkpointsEnvelope({
              checkpoints: [
                {
                  message_id: "msg-001",
                  turn_id: "turn-001",
                  checkpoint_index: 1,
                  sequence: 10,
                  created_at: new Date(Date.now() - 600_000).toISOString(),
                  prompt_preview: "Author migration 00014",
                  attachment_count: 0,
                  file_state: "ready",
                  unavailable_reason: "",
                  files_changed: 1,
                  insertions: 22,
                  deletions: 0,
                },
              ],
              next_cursor: "",
            })
          );
        }
        if (cursor === "cur-page-2") {
          return jsonResponse(
            checkpointsEnvelope({
              checkpoints: [
                {
                  message_id: "msg-002",
                  turn_id: "turn-002",
                  checkpoint_index: 2,
                  sequence: 50,
                  created_at: new Date(Date.now() - 360_000).toISOString(),
                  prompt_preview: "Older turn on page 2",
                  attachment_count: 0,
                  file_state: "ready",
                  unavailable_reason: "",
                  files_changed: 0,
                  insertions: 0,
                  deletions: 0,
                },
              ],
              next_cursor: "",
            })
          );
        }
        return jsonResponse(checkpointsEnvelope({ next_cursor: "cur-page-2" }));
      })
    );

    render(
      <UIProvider>
        <QueryClientProvider client={queryClient}>
          <SessionCheckpointPickerDialog
            onOpenChange={vi.fn()}
            onSelect={onSelect}
            open
            sessionId={SESSION_ID}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    expect(await screen.findByTestId("checkpoint-picker-row-4")).toHaveTextContent(
      "Update token tests"
    );
    expect(screen.getByTestId("checkpoint-picker-row-3")).toHaveTextContent("[1 attachment]");
    expect(screen.getByTestId("checkpoint-picker-row-3")).toHaveTextContent("Conversation only");

    fireEvent.click(screen.getByTestId("checkpoint-picker-load-more"));
    expect(await screen.findByTestId("checkpoint-picker-row-2")).toHaveTextContent(
      "Older turn on page 2"
    );

    const search = screen.getByTestId("checkpoint-picker-search");
    fireEvent.change(search, { target: { value: "migration" } });

    expect(await screen.findByTestId("checkpoint-picker-row-1")).toHaveTextContent(
      "Author migration 00014"
    );
    expect(seenUrls.some(url => url.includes("q=migration") && !url.includes("cursor="))).toBe(
      true
    );

    fireEvent.click(screen.getByTestId("checkpoint-picker-row-1"));
    expect(onSelect).toHaveBeenCalledWith(
      expect.objectContaining({
        messageId: "msg-001",
        checkpointIndex: 1,
        promptPreview: "Author migration 00014",
      })
    );
  });

  it("resets pagination from page 1 when 409 checkpoint_cursor_stale is returned", async () => {
    const queryClient = createQueryClient();
    let page2Attempted = false;

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = new URL(
          typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
          "http://localhost"
        );
        if (url.searchParams.get("cursor") === "stale-cur") {
          page2Attempted = true;
          return jsonResponse(
            {
              error: "The session checkpoints changed. Reload from the first page.",
              code: "checkpoint_cursor_stale",
            },
            409
          );
        }
        return jsonResponse(
          checkpointsEnvelope({
            next_cursor: page2Attempted ? "" : "stale-cur",
            checkpoints: page2Attempted
              ? [
                  {
                    message_id: "msg-fresh",
                    turn_id: "turn-fresh",
                    checkpoint_index: 5,
                    sequence: 160,
                    created_at: new Date().toISOString(),
                    prompt_preview: "Fresh checkpoint after reset",
                    attachment_count: 0,
                    file_state: "ready",
                    unavailable_reason: "",
                    files_changed: 1,
                    insertions: 4,
                    deletions: 1,
                  },
                ]
              : checkpointsEnvelope().checkpoints,
          })
        );
      })
    );

    render(
      <UIProvider>
        <QueryClientProvider client={queryClient}>
          <SessionCheckpointPickerDialog
            onOpenChange={vi.fn()}
            onSelect={vi.fn()}
            open
            sessionId={SESSION_ID}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    await screen.findByTestId("checkpoint-picker-load-more");
    fireEvent.click(screen.getByTestId("checkpoint-picker-load-more"));

    await waitFor(() =>
      expect(screen.getByTestId("checkpoint-picker-row-5")).toHaveTextContent(
        "Fresh checkpoint after reset"
      )
    );
  });

  it("renders Nothing to rewind to yet. when the session has zero checkpoints", async () => {
    const queryClient = createQueryClient();
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => jsonResponse(checkpointsEnvelope({ checkpoints: [], next_cursor: "" })))
    );

    render(
      <UIProvider>
        <QueryClientProvider client={queryClient}>
          <SessionCheckpointPickerDialog
            onOpenChange={vi.fn()}
            onSelect={vi.fn()}
            open
            sessionId={SESSION_ID}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    expect(await screen.findByText("Nothing to rewind to yet.")).toBeInTheDocument();
  });

  // CR-010: fast Enter while search text is still debouncing / fetching must NOT select a stale row.
  it("CR-010: suspends row selection and Enter activation while search debounce or fetch is pending", async () => {
    const queryClient = createQueryClient();
    const onSelect = vi.fn();
    let releaseSearch!: () => void;
    const holdSearch = new Promise<void>(resolve => {
      releaseSearch = resolve;
    });
    let markSearchStarted!: () => void;
    const searchStarted = new Promise<void>(resolve => {
      markSearchStarted = resolve;
    });

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = new URL(
          typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
          "http://localhost"
        );
        if (url.searchParams.get("q") === "migration") {
          markSearchStarted();
          await holdSearch;
          return jsonResponse(
            checkpointsEnvelope({
              checkpoints: [
                {
                  message_id: "msg-001",
                  turn_id: "turn-001",
                  checkpoint_index: 1,
                  sequence: 10,
                  created_at: new Date(Date.now() - 600_000).toISOString(),
                  prompt_preview: "Author migration 00014",
                  attachment_count: 0,
                  file_state: "ready",
                  unavailable_reason: "",
                  files_changed: 1,
                  insertions: 10,
                  deletions: 0,
                },
              ],
            })
          );
        }
        return jsonResponse(checkpointsEnvelope());
      })
    );

    render(
      <UIProvider>
        <QueryClientProvider client={queryClient}>
          <SessionCheckpointPickerDialog
            onOpenChange={vi.fn()}
            onSelect={onSelect}
            open
            sessionId={SESSION_ID}
            workspaceId={WORKSPACE_ID}
          />
        </QueryClientProvider>
      </UIProvider>
    );

    await screen.findByTestId("checkpoint-picker-row-4");
    const search = screen.getByTestId("checkpoint-picker-search");
    fireEvent.change(search, { target: { value: "migration" } });

    // Stale rows are hidden and Enter immediately after typing (during debounce) does not select #4.
    expect(screen.getByTestId("checkpoint-picker-searching")).toBeInTheDocument();
    expect(screen.queryByTestId("checkpoint-picker-row-4")).not.toBeInTheDocument();
    fireEvent.keyDown(search, { key: "Enter", code: "Enter" });
    expect(onSelect).not.toHaveBeenCalled();

    // Once the debounce finishes and the search request is actively in flight, Enter stays blocked.
    await searchStarted;
    expect(screen.getByTestId("checkpoint-picker-searching")).toBeInTheDocument();
    expect(screen.queryByTestId("checkpoint-picker-row-4")).not.toBeInTheDocument();
    fireEvent.keyDown(search, { key: "Enter", code: "Enter" });
    expect(onSelect).not.toHaveBeenCalled();

    releaseSearch();
    const matchedRow = await screen.findByTestId("checkpoint-picker-row-1");
    expect(matchedRow).toHaveTextContent("Author migration 00014");
    // The server result replaces every earlier row, so Enter must select the first match.
    await waitFor(() => expect(matchedRow).toHaveAttribute("aria-selected", "true"));
    fireEvent.keyDown(search, { key: "Enter", code: "Enter" });
    expect(onSelect).toHaveBeenCalledWith(
      expect.objectContaining({ messageId: "msg-001", checkpointIndex: 1 })
    );
  });
});
