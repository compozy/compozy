import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { handlers as profileHandlers } from "@/systems/profiles/mocks";

import { attemptFixture, caseFixture, stepFixture, waitingAttempt } from "../mocks/case-fixtures";
import type { Case, Step } from "../types";
import { renderCases } from "./render-cases";

vi.mock("@/systems/status/hooks/use-daemon-connection-status", () => ({
  useDaemonConnectionStatus: () => "connected",
}));

const stream = vi.hoisted(() => ({
  frame: (_caseId: string) => undefined as void,
}));

vi.mock("../adapters/case-stream", () => ({
  openCaseStream: ({ onChange }: { onChange: (change: { case_id: string }) => void }) => {
    stream.frame = caseId => onChange({ case_id: caseId });
    return () => undefined;
  },
}));

const server = setupServer(...profileHandlers);
let current: Case | "missing" = caseFixture();

beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
afterAll(() => server.close());
afterEach(() => {
  server.resetHandlers();
  current = caseFixture();
});

function serve() {
  server.use(
    http.get("*/api/cases/:id", () =>
      current === "missing"
        ? HttpResponse.json({ error: "not found" }, { status: 404 })
        : HttpResponse.json(current)
    )
  );
}

const ORIGIN = caseFixture().steps[0]!;

/** A step with five attempts: three on the first page, three completed and two failed. */
function pagedStep(): Step {
  return stepFixture({
    attempts: [
      attemptFixture({
        id: "attempt-1",
        status: "completed",
        returned: "I will not change the production settings.",
        started_at: "2026-03-10T10:00:00Z",
        ended_at: "2026-03-10T10:05:00Z",
      }),
      attemptFixture({
        id: "attempt-2",
        status: "failed",
        relation: { kind: "again", to: "attempt-1", evidence: "recorded" },
        started_at: "2026-03-10T10:06:00Z",
        ended_at: "2026-03-10T10:08:00Z",
      }),
      attemptFixture({
        id: "attempt-3",
        status: "completed",
        relation: { kind: "retry", to: "attempt-2", evidence: "recorded" },
        started_at: "2026-03-10T10:10:00Z",
        ended_at: "2026-03-10T10:20:00Z",
      }),
    ],
    chosen_attempt_id: "attempt-3",
    attempts_total: 5,
    status_totals: { completed: 3, failed: 2 },
    relation_counts: { again: 1, retry: 3 },
    first_started_at: "2026-03-10T09:00:00Z",
    last_ended_at: "2026-03-10T10:20:00Z",
    worst_status: "failed",
    next_cursor: "page-2",
  });
}

describe("closed groups (WT-014, WT-016)", () => {
  it("Should count a closed group from the step totals, not from the first page", async () => {
    current = caseFixture({ steps: [ORIGIN, pagedStep()] });
    serve();
    await renderCases("/cases/case-1");

    const group = await screen.findByTestId("group-step-agent");
    expect(group).toHaveTextContent("4 other attempts");
    expect(group).toHaveTextContent("2 failed");
    expect(group).toHaveTextContent("2 completed");
    // 09:00 to 10:20 from the step totals, though the first page starts at 10:00.
    expect(group).toHaveTextContent("1h 20m");
  });

  it("Should say how many attempts of the step the first page holds", async () => {
    current = caseFixture({ steps: [ORIGIN, pagedStep()] });
    serve();
    const user = userEvent.setup();
    await renderCases("/cases/case-1");

    await user.click(await screen.findByTestId("group-step-agent"));

    expect(await screen.findByText("3 of 5 shown")).toBeInTheDocument();
    expect(screen.getByTestId("group-step-agent")).toHaveTextContent("4 other attempts");
  });

  it("Should read an unstated refusal as Completed and show the start of its reply while closed", async () => {
    current = caseFixture({ steps: [ORIGIN, pagedStep()] });
    serve();
    const user = userEvent.setup();
    await renderCases("/cases/case-1");

    const preview = await screen.findByTestId("reply-preview-attempt-1");
    expect(preview).toHaveTextContent("I will not change the production settings.");
    await user.click(screen.getByTestId("group-step-agent"));

    const row = document.querySelector<HTMLElement>('button[data-attempt="attempt-1"]');
    expect(row).not.toBeNull();
    expect(row).toHaveTextContent("Completed");
    expect(row).not.toHaveTextContent("Failed");
  });
});

describe("updates (WT-008)", () => {
  it("Should keep the open groups and the focus when the case is read again", async () => {
    current = caseFixture({ steps: [ORIGIN, pagedStep()] });
    serve();
    const user = userEvent.setup();
    const { client } = await renderCases("/cases/case-1");

    await user.click(await screen.findByTestId("group-step-agent"));
    const row = await waitFor(() => {
      const found = document.querySelector<HTMLElement>('button[data-attempt="attempt-2"]');
      expect(found).not.toBeNull();
      return found!;
    });
    act(() => row.focus());

    current = caseFixture({ steps: [ORIGIN, pagedStep()], updated_at: "2026-03-10T10:30:00Z" });
    await act(() => client.refetchQueries({ queryKey: ["cases"] }));

    expect(screen.getByTestId("group-step-agent")).toHaveAttribute("aria-expanded", "true");
    expect(document.activeElement).toBe(document.querySelector('button[data-attempt="attempt-2"]'));
  });
});

describe("origin not accessible (WT-012)", () => {
  it("Should replace the title and the signals and keep the open action of a session", async () => {
    const accessible = caseFixture();
    current = {
      ...accessible,
      origin: { ...accessible.origin, accessible: false, label: "Hidden monitor" },
    };
    serve();
    await renderCases("/cases/case-1");

    expect(
      await screen.findByRole("heading", { level: 1, name: "Origin not accessible" })
    ).toBeInTheDocument();
    expect(screen.queryByText("Nightly build fails on the test job")).toBeNull();
    expect(screen.queryByText("Hidden monitor")).toBeNull();
    expect(screen.queryByText("build-1042")).toBeNull();
    expect(screen.getAllByRole("link", { name: "Open session" })[0]).toHaveAttribute(
      "href",
      "/session/session-1"
    );
  });

  it("Should give one answer for a case that is absent or denied", async () => {
    current = "missing";
    serve();
    await renderCases("/cases/case-404");

    expect(await screen.findByText("This case isn't available.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Back to cases" })).toBeInTheDocument();
  });
});

function waitingCase(attempts: ReturnType<typeof waitingAttempt>[]): Case {
  const steps = attempts.map((attempt, index) =>
    stepFixture({
      id: `step-${index}`,
      label: `Agent ${index}`,
      attempts: [{ ...attempt, step_id: `step-${index}` }],
      chosen_attempt_id: attempt.id,
      status_totals: { waiting: 1 },
      waiting_operator: 1,
      worst_status: "waiting",
    })
  );
  return caseFixture({ state: "needs_operator", needs_operator: true, steps: [ORIGIN, ...steps] });
}

const noticeRows = (notice: HTMLElement) =>
  within(notice)
    .getAllByRole("listitem")
    .map(item => item.textContent ?? "");

describe("several sessions need the operator (WT-020)", () => {
  it("Should show one notice with the count and one row for each, oldest first", async () => {
    current = waitingCase([
      waitingAttempt("ask-new", "2026-03-10T10:05:00Z", "session-new"),
      waitingAttempt("ask-old", "2026-03-10T10:01:00Z", "session-old"),
    ]);
    serve();
    await renderCases("/cases/case-1");

    const notice = await screen.findByRole("status", { name: "2 sessions need you" });
    const rows = noticeRows(notice);
    expect(rows).toHaveLength(2);
    expect(rows[0]).toContain("Allow the change of ask-old");
    expect(rows[1]).toContain("Allow the change of ask-new");
    expect(within(notice).getAllByRole("link", { name: /^Open session: / })).toHaveLength(2);
  });

  it("Should show three of four sessions and a way to show all four", async () => {
    current = waitingCase(
      ["a", "b", "c", "d"].map((id, index) =>
        waitingAttempt(`ask-${id}`, `2026-03-10T10:0${index}:00Z`, `session-${id}`)
      )
    );
    serve();
    const user = userEvent.setup();
    await renderCases("/cases/case-1");

    const notice = await screen.findByRole("status", { name: "4 sessions need you" });
    expect(noticeRows(notice)).toHaveLength(3);
    await user.click(within(notice).getByRole("button", { name: "Show all 4" }));

    expect(noticeRows(notice)).toHaveLength(4);
  });

  it("Should take a session answered elsewhere out of the notice", async () => {
    current = waitingCase([
      waitingAttempt("ask-new", "2026-03-10T10:05:00Z", "session-new"),
      waitingAttempt("ask-old", "2026-03-10T10:01:00Z", "session-old"),
    ]);
    serve();
    const { client } = await renderCases("/cases/case-1");
    await screen.findByRole("status", { name: "2 sessions need you" });

    current = waitingCase([waitingAttempt("ask-new", "2026-03-10T10:05:00Z", "session-new")]);
    await act(() => client.refetchQueries({ queryKey: ["cases"] }));

    expect(await screen.findByRole("status", { name: "Agent 0 needs you" })).toHaveTextContent(
      "Allow the change of ask-new"
    );
    expect(screen.queryByText("Allow the change of ask-old")).toBeNull();
  });
});

describe("long cases (WT-014)", () => {
  it("Should load more attempts by page without changing the totals of the group", async () => {
    current = caseFixture({ steps: [ORIGIN, pagedStep()] });
    serve();
    server.use(
      http.get("*/api/cases/:id/attempts", () =>
        HttpResponse.json({
          attempts: [
            ...pagedStep().attempts,
            attemptFixture({ id: "attempt-4", started_at: "2026-03-10T10:30:00Z" }),
            attemptFixture({ id: "attempt-5", started_at: "2026-03-10T10:40:00Z" }),
          ],
          total: 5,
          next_cursor: "",
        })
      )
    );
    const user = userEvent.setup();
    await renderCases("/cases/case-1");
    await user.click(await screen.findByTestId("group-step-agent"));

    await user.click(screen.getByRole("button", { name: "Show 2 more" }));

    await waitFor(() =>
      expect(document.activeElement).toBe(
        document.querySelector('button[data-attempt="attempt-4"]')
      )
    );
    expect(screen.queryByText("3 of 5 shown")).toBeNull();
    const group = screen.getByTestId("group-step-agent");
    expect(group).toHaveTextContent("4 other attempts");
    expect(group).toHaveTextContent("2 failed");
  });
});

describe("live updates (WT-008)", () => {
  it("Should read the case again on a frame and keep the open group and the focus", async () => {
    current = caseFixture({ steps: [ORIGIN, pagedStep()] });
    serve();
    const user = userEvent.setup();
    await renderCases("/cases/case-1");
    await user.click(await screen.findByTestId("group-step-agent"));
    const row = document.querySelector<HTMLElement>('button[data-attempt="attempt-2"]')!;
    act(() => row.focus());

    current = caseFixture({ steps: [ORIGIN, pagedStep()], title: "The build fails again" });
    act(() => stream.frame("case-1"));

    expect(
      await screen.findByRole("heading", { level: 1, name: "The build fails again" })
    ).toBeInTheDocument();
    expect(screen.getByTestId("group-step-agent")).toHaveAttribute("aria-expanded", "true");
    expect(document.activeElement).toBe(document.querySelector('button[data-attempt="attempt-2"]'));
  });
});
