import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { toast } from "@compozy/ui";

import { handlers as profileHandlers } from "@/systems/profiles/mocks";
import { profileViewStore } from "@/systems/profiles/stores/profile-view-store";

import { attemptFixture, caseFixture, stepFixture, waitingAttempt } from "../mocks/case-fixtures";
import type { Case, CaseOutcome, Step } from "../types";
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

const STATED: CaseOutcome = {
  kind: "resolved",
  strength: 3,
  stated_by: "operator",
  evidence: "recorded",
  at: "2026-03-10T11:00:00Z",
  note: "Fixed by hand",
};

interface Writes {
  posted: { kind: string; note?: string; idempotency_key?: string }[];
  /** The profile that each write names. */
  profiles: (string | null)[];
  withdrawn: number;
  /** The status of the next writes; 201 records the statement. */
  status: number;
}

/** The daemon side of a statement: the case changes only through these two routes. */
function serveStatements(): Writes {
  const writes: Writes = { posted: [], profiles: [], withdrawn: 0, status: 201 };
  serve();
  server.use(
    http.post("*/api/cases/:id/outcome", async ({ request }) => {
      writes.profiles.push(new URL(request.url).searchParams.get("profile"));
      writes.posted.push((await request.json()) as Writes["posted"][number]);
      if (writes.status === 0) return HttpResponse.error();
      if (writes.status !== 201) {
        return HttpResponse.json({ error: "refused" }, { status: writes.status });
      }
      current = caseFixture({ state: "resolved", outcome: STATED });
      return HttpResponse.json(
        { created: true, outcome: STATED, case: { id: "case-1", state: "resolved" } },
        { status: 201 }
      );
    }),
    http.delete("*/api/cases/:id/outcome", ({ request }) => {
      if (current === "missing") return new HttpResponse(null, { status: 404 });
      writes.profiles.push(new URL(request.url).searchParams.get("profile"));
      const standing = current.outcome;
      if (standing?.at !== new URL(request.url).searchParams.get("stated_at")) {
        return HttpResponse.json({
          withdrawn: false,
          outcome: standing,
          case: { id: "case-1", state: current.state },
        });
      }
      writes.withdrawn += 1;
      current = caseFixture();
      return HttpResponse.json({ withdrawn: true, case: { id: "case-1", state: "settled" } });
    })
  );
  return writes;
}

async function openStatement(user: ReturnType<typeof userEvent.setup>, choice = "Resolved") {
  await user.click(await screen.findByRole("button", { name: "State result" }));
  await user.click(await screen.findByRole("menuitem", { name: choice }));
  return screen.findByRole("form", { name: choice });
}

describe("state a result (WT-015, WT-001)", () => {
  const success = vi.spyOn(toast, "success");
  const info = vi.spyOn(toast, "info");
  afterEach(() => {
    success.mockClear();
    info.mockClear();
  });

  const undo = () => success.mock.calls.find(call => call[1]?.action)![1]!.action!.onClick;

  it("Should send one statement, show the author from the new read and return the focus", async () => {
    const writes = serveStatements();
    const user = userEvent.setup();
    await renderCases("/cases/case-1");

    const form = await openStatement(user);
    await user.type(
      within(form).getByRole("textbox", { name: "Note (optional)" }),
      "Fixed by hand"
    );
    await user.dblClick(within(form).getByRole("button", { name: "Mark as resolved" }));

    const withdraw = await screen.findByRole("button", { name: "Withdraw result" });
    await waitFor(() => expect(document.activeElement).toBe(withdraw));
    expect(screen.getByText(/Stated by you/)).toBeInTheDocument();
    expect(writes.posted).toHaveLength(1);
    expect(writes.posted[0]).toMatchObject({ kind: "resolved", note: "Fixed by hand" });
    expect(success).toHaveBeenCalledWith("Result stated: Resolved", expect.anything());
  });

  it("Should state and undo in the profile of the case while every profile is on screen", async () => {
    profileViewStore.trigger.viewChanged({ view: { kind: "aggregate" } });
    const writes = serveStatements();
    const user = userEvent.setup();
    await renderCases("/cases/case-1");

    const form = await openStatement(user);
    await user.click(within(form).getByRole("button", { name: "Mark as resolved" }));
    await screen.findByRole("button", { name: "Withdraw result" });
    act(() => undo()!());

    await waitFor(() => expect(writes.withdrawn).toBe(1));
    expect(writes.profiles).toEqual(["consulting", "consulting"]);
    act(() => profileViewStore.trigger.viewCleared());
  });

  it("Should send nothing on cancel or Escape and give the focus back", async () => {
    const writes = serveStatements();
    const user = userEvent.setup();
    await renderCases("/cases/case-1");

    const form = await openStatement(user);
    await user.click(within(form).getByRole("button", { name: "Cancel" }));
    const button = screen.getByRole("button", { name: "State result" });
    await waitFor(() => expect(document.activeElement).toBe(button));
    await openStatement(user);
    await user.keyboard("{Escape}");

    await waitFor(() => expect(screen.queryByRole("form")).toBeNull());
    await waitFor(() => expect(document.activeElement).toBe(button));
    expect(writes.posted).toHaveLength(0);
  });

  it.each([
    [0, "Couldn't save the result. Try again."],
    [403, "You can't state a result for this case."],
    [404, "This case isn't available any more."],
    [409, "This request was already used with other content. Try again."],
  ])("Should keep the note and say what happened on status %i", async (status, text) => {
    const writes = serveStatements();
    writes.status = status;
    const user = userEvent.setup();
    await renderCases("/cases/case-1");

    const form = await openStatement(user);
    const note = within(form).getByRole("textbox", { name: "Note (optional)" });
    await user.type(note, "Fixed by hand");
    await user.click(within(form).getByRole("button", { name: "Mark as resolved" }));

    expect(await within(form).findByRole("alert")).toHaveTextContent(text);
    expect(note).toHaveValue("Fixed by hand");
    writes.status = 201;
    await user.click(within(form).getByRole("button", { name: "Mark as resolved" }));
    await screen.findByRole("button", { name: "Withdraw result" });

    const [first, second] = writes.posted;
    // Only a conflict says that the key is spent.
    expect(second!.idempotency_key === first!.idempotency_key).toBe(status !== 409);
  });

  it("Should undo the statement that the daemon returned", async () => {
    const writes = serveStatements();
    const user = userEvent.setup();
    await renderCases("/cases/case-1");
    const form = await openStatement(user);
    await user.click(within(form).getByRole("button", { name: "Mark as resolved" }));
    await screen.findByRole("button", { name: "Withdraw result" });

    act(() => undo()());

    await screen.findByRole("button", { name: "State result" });
    expect(writes.withdrawn).toBe(1);
  });

  it("Should never undo a newer statement", async () => {
    const writes = serveStatements();
    const user = userEvent.setup();
    await renderCases("/cases/case-1");
    const form = await openStatement(user);
    await user.click(within(form).getByRole("button", { name: "Mark as resolved" }));
    await screen.findByRole("button", { name: "Withdraw result" });

    current = caseFixture({
      state: "resolved",
      outcome: { ...STATED, at: "2026-03-10T11:05:00Z", note: "Stated from the terminal" },
    });
    act(() => undo()());

    await waitFor(() =>
      expect(info).toHaveBeenCalledWith("Nothing was withdrawn. You stated a newer result.")
    );
    expect(writes.withdrawn).toBe(0);
  });

  it("Should withdraw later with no confirmation", async () => {
    current = caseFixture({ state: "resolved", outcome: STATED });
    const writes = serveStatements();
    const user = userEvent.setup();
    await renderCases("/cases/case-1");

    await user.click(await screen.findByRole("button", { name: "Withdraw result" }));

    const button = await screen.findByRole("button", { name: "State result" });
    await waitFor(() => expect(document.activeElement).toBe(button));
    expect(writes.withdrawn).toBe(1);
  });

  it("Should name the live work and say that a statement stops none of it", async () => {
    const attempts = [attemptFixture({ id: "attempt-1", status: "running" })];
    current = caseFixture({
      steps: [ORIGIN, stepFixture({ attempts, status_totals: { running: 1 } })],
    });
    serveStatements();
    const user = userEvent.setup();
    await renderCases("/cases/case-1");

    const form = await openStatement(user);

    expect(form).toHaveTextContent("1 session is still working. This doesn't stop it.");
  });

  it("Should not offer no action needed beside a stronger result", async () => {
    current = caseFixture({
      outcome: { kind: "resolved", strength: 3, stated_by: "origin", evidence: "recorded" },
    });
    serve();
    const user = userEvent.setup();
    await renderCases("/cases/case-1");

    await user.click(await screen.findByRole("button", { name: "State result" }));

    expect(await screen.findByRole("menuitem", { name: "Resolved" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "No action needed" })).toBeNull();
  });

  it("Should give no control to a reader without the origin", async () => {
    const accessible = caseFixture();
    current = { ...accessible, origin: { ...accessible.origin, accessible: false } };
    serve();
    await renderCases("/cases/case-1");

    await screen.findByRole("heading", { level: 1 });
    expect(screen.queryByRole("button", { name: "State result" })).toBeNull();
  });
});

describe("state a result in pt-BR (WT-010)", () => {
  const initialLocale = getLocalePreference();
  afterEach(() => {
    act(() => setLocalePreference(initialLocale));
  });

  it("Should translate the control, the confirmation and the plural of live work", async () => {
    const attempts = [
      attemptFixture({ id: "attempt-1", status: "running" }),
      attemptFixture({
        id: "attempt-2",
        status: "queued",
        session: { accessible: true, session_id: "session-2" },
      }),
    ];
    current = caseFixture({
      steps: [ORIGIN, stepFixture({ attempts, status_totals: { running: 1, queued: 1 } })],
    });
    serve();
    act(() => setLocalePreference("pt-BR"));
    const user = userEvent.setup();
    await renderCases("/cases/case-1");

    await user.click(await screen.findByRole("button", { name: "Informar resultado" }));
    await user.click(await screen.findByRole("menuitem", { name: "Nenhuma ação necessária" }));

    const form = await screen.findByRole("form", { name: "Nenhuma ação necessária" });
    expect(form).toHaveTextContent("2 sessões ainda estão trabalhando. Isto não as interrompe.");
    expect(
      within(form).getByRole("button", { name: "Marcar como sem ação necessária" })
    ).toBeInTheDocument();
  });
});
