import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { toast } from "@compozy/ui";

import { handlers as profileHandlers } from "@/systems/profiles/mocks";
import { profileViewStore } from "@/systems/profiles/stores/profile-view-store";

import { attemptFixture, caseFixture, stepFixture, waitingAttempt } from "../mocks/case-fixtures";
import type { Attempt, Case, CaseOutcome, Step } from "../types";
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

  it("Should keep the selection in sight when a page puts it inside its parent", async () => {
    current = caseFixture({
      steps: [ORIGIN, pagedStep()],
      links: [
        { id: "ask", from: "attempt-4", to: "attempt-1", kind: "delegated", evidence: "recorded" },
      ],
    });
    serve();
    server.use(
      http.get("*/api/cases/:id/attempts", () =>
        HttpResponse.json({
          attempts: [
            ...pagedStep().attempts,
            attemptFixture({ id: "attempt-4", started_at: "2026-03-10T09:59:00Z" }),
          ],
          total: 5,
          next_cursor: "",
        })
      )
    );
    const user = userEvent.setup();
    await renderCases("/cases/case-1?attempt=attempt-1");
    const selected = () => document.querySelector('[data-attempt="attempt-1"]');
    await waitFor(() => expect(selected()).toBeInTheDocument());

    await user.click(screen.getByRole("button", { name: "Show 2 more" }));

    const nest = await screen.findByTestId("group-nest-attempt-4");
    expect(selected()).toBeInTheDocument();
    await user.click(nest);
    expect(selected()).toBeNull();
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
    expect(form).toHaveTextContent("2 sessões ainda estão trabalhando. Isto não as faz parar.");
    expect(
      within(form).getByRole("button", { name: "Marcar como sem ação necessária" })
    ).toBeInTheDocument();
  });
});

/** One agent step on the path with the given attempts; the chosen one is its chapter. */
const agentStep = (attempts: ReturnType<typeof attemptFixture>[], chosen: string) =>
  stepFixture({ attempts, chosen_attempt_id: chosen });

const sessionOf = (id: string, title = id) => ({
  accessible: true,
  session_id: id,
  workspace_id: "workspace-1",
  agent_name: "triage",
  title,
});

describe("exchange of one step (US-004, US-005, US-006)", () => {
  const resumed = () =>
    agentStep(
      [
        attemptFixture({ id: "attempt-1", ended_at: "2026-03-10T10:05:00Z" }),
        attemptFixture({
          id: "attempt-2",
          relation: { kind: "resumed", to: "attempt-1", evidence: "recorded" },
          started_at: "2026-03-10T10:15:00Z",
        }),
      ],
      "attempt-2"
    );

  it("Should name the session whose message resumed the work", async () => {
    current = caseFixture({
      steps: [ORIGIN, resumed()],
      links: [
        {
          id: "message",
          from: "attempt-other",
          to: "attempt-2",
          kind: "prompted",
          evidence: "recorded",
          sender: { title: "Release room", session: sessionOf("session-9", "Release room") },
        },
      ],
    });
    serve();
    await renderCases("/cases/case-1");

    expect(
      await screen.findByText("Resumed after a message from Release room.")
    ).toBeInTheDocument();
    expect(screen.queryByText(/Got stuck/)).toBeNull();
  });

  it.each([
    {
      name: "another session of the case",
      link: { from: "attempt-asker" },
      text: "Resumed after a message from Coordinator.",
    },
    {
      name: "a sender without a name",
      link: { from: "", sender: { title: "", session: null } },
      text: "Resumed after a message.",
    },
    {
      name: "a sender whose attempt is not loaded",
      link: { from: "attempt-not-loaded" },
      text: "Resumed after a message.",
    },
  ])("Should tell a resume after a message of $name", async ({ link, text }) => {
    const asker = attemptFixture({
      id: "attempt-asker",
      step_id: "step-asker",
      session: sessionOf("session-asker", "Coordinator"),
    });
    current = caseFixture({
      steps: [
        ORIGIN,
        stepFixture({ id: "step-asker", on_main_path: false, attempts: [asker] }),
        resumed(),
      ],
      links: [{ id: "message", to: "attempt-2", kind: "prompted", evidence: "recorded", ...link }],
    });
    serve();
    await renderCases("/cases/case-1");

    expect(await screen.findByText(text)).toBeInTheDocument();
  });

  it("Should say that a queued attempt still waits for its reply", async () => {
    current = caseFixture({
      steps: [
        ORIGIN,
        agentStep(
          [
            attemptFixture({
              id: "attempt-queued",
              status: "queued",
              started_at: undefined,
              ended_at: undefined,
              returned: undefined,
            }),
          ],
          "attempt-queued"
        ),
      ],
    });
    serve();
    await renderCases("/cases/case-1?attempt=attempt-queued");

    expect((await screen.findAllByText("Still waiting for a reply")).length).toBeGreaterThan(0);
  });

  it("Should keep the stall wording for a resume that no message explains", async () => {
    current = caseFixture({ steps: [ORIGIN, resumed()] });
    serve();
    await renderCases("/cases/case-1");

    expect(await screen.findByText(/Got stuck, then continued/)).toBeInTheDocument();
  });

  const askedCase = (runs: Attempt[], overrides: Partial<Case> = {}) =>
    caseFixture({
      steps: [
        ORIGIN,
        agentStep(runs, "attempt-asker"),
        stepFixture({
          id: "step-worker",
          label: "Worker",
          period: (overrides.periods?.length ?? 0) > 1 ? 1 : undefined,
          attempts: [
            attemptFixture({
              id: "attempt-asked",
              step_id: "step-worker",
              session: sessionOf("session-worker"),
              asked: "Read the logs",
              returned: "The disk is full",
              ended_at: "2026-03-10T10:20:00Z",
            }),
          ],
        }),
      ],
      links: [
        {
          id: "ask",
          from: "attempt-asker",
          to: "attempt-asked",
          kind: "delegated",
          evidence: "recorded",
        },
      ],
      ...overrides,
    });
  const askerRun = (overrides: Partial<Attempt> = {}) =>
    attemptFixture({
      id: "attempt-asker",
      session: sessionOf("session-asker"),
      asked: "Watch the build",
      returned: "Delegated",
      ended_at: "2026-03-10T10:05:00Z",
      ...overrides,
    });

  it.each([
    ["the session that asked had ended", askedCase([askerRun()])],
    [
      "the session that asked had ended, also when it works again later",
      askedCase([
        askerRun(),
        askerRun({
          id: "attempt-again",
          returned: undefined,
          status: "running",
          started_at: "2026-03-10T10:30:00Z",
          ended_at: undefined,
        }),
      ]),
    ],
    [
      "the result of an earlier period, before the signal returned",
      askedCase([askerRun({ ended_at: "2026-03-10T10:40:00Z", returned: undefined })], {
        periods: [
          {
            index: 1,
            started_at: "2026-03-10T10:00:00Z",
            resolved_at: "2026-03-10T10:15:00Z",
            ended_at: "2026-03-10T10:30:00Z",
          },
          { index: 2, started_at: "2026-03-10T10:30:00Z" },
        ],
      }),
    ],
    [
      "the first result of the only period",
      askedCase([askerRun({ ended_at: "2026-03-10T10:40:00Z", returned: undefined })], {
        periods: [
          {
            index: 1,
            started_at: "2026-03-10T10:00:00Z",
            resolved_at: "2026-03-10T10:15:00Z",
          },
        ],
      }),
    ],
  ])("Should mark a reply that came after %s", async (_, data) => {
    current = data;
    serve();
    await renderCases("/cases/case-1?attempt=attempt-asked");

    expect((await screen.findAllByText(/^Late reply/)).length).toBeGreaterThan(0);
  });

  it.each([
    { kind: "delegated", titles: 1, missing: 0 },
    { kind: "picked", titles: 0, missing: 1 },
  ])(
    "Should show the title as the request only for a delegation: $kind",
    async ({ kind, titles, missing }) => {
      current = caseFixture({
        steps: [
          ORIGIN,
          agentStep([attemptFixture({ asked: undefined, title: "Fix the timeout" })], "attempt-1"),
        ],
        links: [{ id: "entry", from: ORIGIN.id, to: "attempt-1", kind, evidence: "recorded" }],
      });
      serve();
      await renderCases("/cases/case-1");
      await screen.findByText(titles > 0 ? "Fix the timeout" : "Asked: Not recorded");

      expect(screen.queryAllByText("Fix the timeout")).toHaveLength(titles);
      expect(screen.queryAllByText("Asked: Not recorded")).toHaveLength(missing);
    }
  );

  it("Should say how long a reply is awaited and name a request that was not recorded", async () => {
    current = caseFixture({
      steps: [
        ORIGIN,
        agentStep(
          [attemptFixture({ status: "running", ended_at: undefined, asked: undefined, title: "" })],
          "attempt-1"
        ),
      ],
    });
    serve();
    await renderCases("/cases/case-1");

    expect(await screen.findByText(/Still waiting for a reply, for/)).toBeInTheDocument();
    expect(screen.getByText("Asked: Not recorded")).toBeInTheDocument();
  });

  it("Should show the error of a failed attempt on its row, before the row opens", async () => {
    current = caseFixture({
      steps: [
        ORIGIN,
        agentStep(
          [
            attemptFixture({
              id: "attempt-1",
              status: "failed",
              error: { code: "probe_rejected", detail: "The probe was rejected" },
            }),
            attemptFixture({ id: "attempt-2", started_at: "2026-03-10T10:30:00Z" }),
          ],
          "attempt-2"
        ),
      ],
    });
    serve();
    const user = userEvent.setup();
    await renderCases("/cases/case-1");

    await user.click(await screen.findByTestId("group-step-agent"));

    expect(await screen.findByText("The probe was rejected")).toBeInTheDocument();
    expect(screen.getByText("probe_rejected")).toBeInTheDocument();
    expect(document.querySelector('button[data-attempt="attempt-1"]')).toHaveTextContent("20m");
  });

  const nestedCase = () => {
    const level = (id: string, status = "completed") =>
      attemptFixture({ id, status, step_id: "step-sub", session: sessionOf(`session-${id}`) });
    return caseFixture({
      steps: [
        ORIGIN,
        stepFixture(),
        stepFixture({
          id: "step-sub",
          label: "Helper",
          on_main_path: false,
          attached_to: "step-agent",
          attempts: [level("attempt-a"), level("attempt-b"), level("attempt-c", "failed")],
          status_totals: { completed: 2, failed: 1 },
        }),
      ],
      links: [
        ["attempt-1", "attempt-a"],
        ["attempt-a", "attempt-b"],
        ["attempt-b", "attempt-c"],
      ].map(([from, to]) => ({
        id: `ask-${to}`,
        from: from!,
        to: to!,
        kind: "delegated",
        evidence: "recorded",
      })),
    });
  };

  it("Should nest the levels of subagents, closed with their count and worst outcome", async () => {
    current = nestedCase();
    serve();
    const user = userEvent.setup();
    await renderCases("/cases/case-1");

    await user.click(await screen.findByTestId("group-step-agent"));

    const nested = screen.getByTestId("group-nest-attempt-a");
    expect(nested).toHaveTextContent("2 nested attempts");
    expect(nested).toHaveTextContent("1 failed");
    expect(document.querySelector('[data-attempt="attempt-b"]')).toBeNull();

    nested.focus();
    await user.keyboard("{ArrowRight}");
    expect(await screen.findByTestId("group-nest-attempt-b")).toHaveTextContent("1 nested attempt");
    await user.keyboard("{ArrowLeft}{ArrowLeft}");
    expect(document.querySelector('[data-nav="attempt-a"]')).toHaveFocus();
  });

  it("Should open every level above an attempt that the address names", async () => {
    current = nestedCase();
    serve();
    await renderCases("/cases/case-1?attempt=attempt-c");

    await waitFor(() =>
      expect(document.querySelector('[data-nav="attempt-c"]')).toHaveAttribute(
        "aria-expanded",
        "true"
      )
    );
  });
});

describe("unknown state (US-003 EC-3)", () => {
  it("Should lead from Unknown to what is missing", async () => {
    const lost = agentStep(
      [attemptFixture({ id: "attempt-1" }), attemptFixture({ id: "lost" })],
      "attempt-1"
    );
    current = caseFixture({
      state: "unknown",
      steps: [ORIGIN, lost],
      gaps: [{ id: "gap-1", kind: "creator_missing", between: ["attempt-1", "lost"] }],
    });
    serve();
    const user = userEvent.setup();
    await renderCases("/cases/case-1");
    expect(document.querySelector('[data-nav="lost"]')).toBeNull();

    await user.click(await screen.findByRole("button", { name: "Show what is missing" }));

    expect(await screen.findByText(/who created this session/i)).toBeInTheDocument();
    expect(document.querySelector('[data-nav="lost"]')).toBeInTheDocument();
  });

  it("Should leave filtered events for the attempt that has the missing record", async () => {
    const lost = agentStep(
      [attemptFixture({ id: "attempt-1" }), attemptFixture({ id: "lost" })],
      "attempt-1"
    );
    current = caseFixture({
      state: "unknown",
      steps: [ORIGIN, lost],
      gaps: [{ id: "gap-1", kind: "creator_missing", between: ["attempt-1", "lost"] }],
    });
    serve();
    const user = userEvent.setup();
    const { router } = await renderCases("/cases/case-1?view=events&kind=failed");

    await user.click(await screen.findByRole("button", { name: "Show what is missing" }));

    await waitFor(() =>
      expect(router.state.location.search).toMatchObject({ view: "path", attempt: "lost" })
    );
    expect(document.querySelector('[data-nav="lost"]')).toBeInTheDocument();
  });
});

describe("the way back to a case (US-009 AC-3)", () => {
  it("Should restore the open groups and the scroll after a session", async () => {
    current = caseFixture({ steps: [ORIGIN, pagedStep()] });
    serve();
    const user = userEvent.setup();
    const { router } = await renderCases("/cases/case-1");
    await user.click(await screen.findByTestId("group-step-agent"));
    const scroller = () => document.querySelector<HTMLElement>("[data-place]")!;
    scroller().scrollTop = 120;
    fireEvent.scroll(scroller());

    await act(() => router.navigate({ to: "/session/$id", params: { id: "session-1" } }));
    expect(await screen.findByText("Session window")).toBeInTheDocument();
    await act(() => router.navigate({ to: "/cases/$id", params: { id: "case-1" } }));

    expect(await screen.findByTestId("group-step-agent")).toHaveAttribute("aria-expanded", "true");
    expect(scroller().scrollTop).toBe(120);
  });
});
