import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { handlers as profileHandlers } from "@/systems/profiles/mocks";

import {
  attemptFixture,
  caseEventFixture,
  caseFixture,
  eventsPageFixture,
  stepFixture,
} from "../mocks/case-fixtures";
import type { Case, CaseEvent, EventsPage } from "../types";
import { renderCases } from "./render-cases";

vi.mock("@/systems/status/hooks/use-daemon-connection-status", () => ({
  useDaemonConnectionStatus: () => "connected",
}));

const server = setupServer(...profileHandlers);
let current: Case = caseFixture();
const reads: URLSearchParams[] = [];
let answer: (query: URLSearchParams) => EventsPage = () => eventsPageFixture();
const initialLocale = getLocalePreference();

beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
afterAll(() => server.close());
afterEach(() => {
  server.resetHandlers();
  current = caseFixture();
  answer = () => eventsPageFixture();
  reads.length = 0;
  act(() => setLocalePreference(initialLocale));
});

function serve() {
  server.use(
    http.get("*/api/cases/:id", () => HttpResponse.json(current)),
    http.get("*/api/cases/:id/events", ({ request }) => {
      const query = new URL(request.url).searchParams;
      reads.push(query);
      return HttpResponse.json(answer(query));
    })
  );
}

const signal = (id: string, minute: number, overrides: Partial<CaseEvent> = {}) =>
  caseEventFixture({
    id,
    kind: "signal_collected",
    at: `2026-03-10T10:0${minute}:00Z`,
    signal_key: "build-1042",
    attempt_id: undefined,
    step_id: undefined,
    summary: undefined,
    ...overrides,
  });

const message = (id: string, minute: number) =>
  caseEventFixture({ id, kind: "prompted", at: `2026-03-10T10:0${minute}:00Z`, summary: id });

async function renderEvents(path = "/cases/case-1?view=events") {
  serve();
  const user = userEvent.setup();
  const rendered = await renderCases(path);
  const log = await screen.findByRole("region", { name: "Complete tracking" });
  return { ...rendered, user, log };
}

describe("noise in All events (WT-019)", () => {
  it("Should fold consecutive repeats into one row that opens to all of them", async () => {
    // The first one is the signal's first sighting, so it keeps its own row.
    const first = signal("first", 0, { at: "2026-03-10T09:58:00Z" });
    answer = () =>
      eventsPageFixture({ events: [first, signal("r1", 1), signal("r2", 2), signal("r3", 3)] });
    const { user, log } = await renderEvents();

    const fold = await within(log).findByRole("button", { name: /3 repeated signals/ });
    expect(fold).toHaveAttribute("aria-expanded", "false");
    await user.click(fold);

    expect(within(log).getAllByText("Signal found")).toHaveLength(4);
  });

  it("Should keep a failure between messages visible and list messages by default", async () => {
    answer = () =>
      eventsPageFixture({
        events: [
          message("message one", 1),
          caseEventFixture({ id: "failed", kind: "failed", at: "2026-03-10T10:02:00Z" }),
          message("message two", 3),
        ],
      });
    const { log } = await renderEvents();

    expect(await within(log).findByText("message one")).toBeInTheDocument();
    expect(within(log).getByText("Failed")).toBeInTheDocument();
    expect(within(log).getByText("message two")).toBeInTheDocument();
  });

  it("Should say or more for a run that can go on past the loaded events", async () => {
    answer = query =>
      query.get("from") === "end"
        ? eventsPageFixture({ events: [signal("late", 9)], total: 80, total_unfiltered: 80 })
        : eventsPageFixture({
            events: [signal("r1", 1), signal("r2", 2)],
            total: 80,
            total_unfiltered: 80,
            next_cursor: "next",
          });
    const { log } = await renderEvents();

    expect(
      await within(log).findByRole("button", { name: /2 or more repeated signals/ })
    ).toBeInTheDocument();
    // The end of the case is in sight before the middle is loaded.
    expect(within(log).getByRole("button", { name: /Show \d+ more/ })).toBeInTheDocument();
    expect(await within(log).findByText("3 of 80 loaded")).toBeInTheDocument();
  });

  it("Should fold nothing when the reader turns the noise choice off", async () => {
    answer = () => eventsPageFixture({ events: [signal("r1", 1), signal("r2", 2)] });
    const { user, log } = await renderEvents();
    await within(log).findByRole("button", { name: /2 repeated signals/ });

    await user.click(screen.getByRole("button", { name: "View options" }));
    await user.click(await screen.findByRole("menuitemcheckbox", { name: "Repeated signals" }));

    await waitFor(() =>
      expect(within(log).queryByRole("button", { name: /repeated signals/ })).toBeNull()
    );
    expect(within(log).getAllByText("Signal found")).toHaveLength(2);
  });

  it("Should keep the noise choice of one window out of another window", async () => {
    answer = () => eventsPageFixture({ events: [signal("r1", 1), signal("r2", 2)] });
    const first = await renderEvents();
    await first.user.click(screen.getByRole("button", { name: "View options" }));
    await first.user.click(
      await screen.findByRole("menuitemcheckbox", { name: "Repeated signals" })
    );
    await waitFor(() =>
      expect(within(first.log).queryByRole("button", { name: /repeated signals/ })).toBeNull()
    );
    first.unmount();

    const second = await renderEvents();
    expect(
      await within(second.log).findByRole("button", { name: /2 repeated signals/ })
    ).toBeInTheDocument();
  });
});

describe("evidence and missing records (WT-002)", () => {
  it("Should name derived events, events with no time and each missing record", async () => {
    current = caseFixture({
      gaps: [
        { id: "gap-1", kind: "journal_cleared" },
        { id: "gap-2", kind: "event_expired" },
      ],
    });
    answer = () =>
      eventsPageFixture({
        events: [
          caseEventFixture({ id: "derived", evidence: "derived" }),
          caseEventFixture({ id: "untimed", kind: "stalled", at: undefined }),
        ],
      });
    const { log } = await renderEvents();

    expect(await within(log).findByText("Derived")).toBeInTheDocument();
    expect(within(log).getByText("Time not recorded")).toBeInTheDocument();
    expect(within(log).getByText("Details were cleared")).toBeInTheDocument();
    expect(within(log).getByText("Events expired")).toBeInTheDocument();
  });

  it("Should name a missing record of no shown attempt in the path", async () => {
    current = caseFixture({ gaps: [{ id: "gap-1", kind: "creator_missing" }] });
    serve();
    await renderCases("/cases/case-1");

    expect(await screen.findByText("Missing record: who created this session")).toBeInTheDocument();
  });
});

function longCase(): Case {
  return caseFixture({
    steps: [
      stepFixture({
        attempts: [attemptFixture({ id: "attempt-1" })],
        attempts_total: 30,
        status_totals: { completed: 30 },
        next_cursor: "page-2",
      }),
    ],
  });
}

describe("view and selection (E2E-006)", () => {
  it("Should keep the selection across views and open its group when it was not loaded", async () => {
    current = longCase();
    const far = attemptFixture({ id: "attempt-far" });
    server.use(
      http.get("*/api/cases/:id", ({ request }) =>
        HttpResponse.json(
          new URL(request.url).searchParams.get("attempt_id") === "attempt-far"
            ? caseFixture({
                steps: [stepFixture({ ...current.steps[0], attempts: [far] })],
              })
            : current
        )
      ),
      http.get("*/api/cases/:id/events", () =>
        HttpResponse.json(
          eventsPageFixture({
            events: [caseEventFixture({ id: "far-event", attempt_id: "attempt-far" })],
          })
        )
      )
    );
    const user = userEvent.setup();
    const { router } = await renderCases("/cases/case-1?view=events");

    await user.click(await screen.findByRole("button", { name: /Look at the failing job/ }));
    expect(router.state.location.search).toMatchObject({ attempt: "attempt-far", view: "events" });
    await user.click(screen.getByText("Path"));

    expect(router.state.location.search).toMatchObject({ attempt: "attempt-far", view: "path" });
    await waitFor(() =>
      expect(screen.getByTestId("group-step-agent")).toHaveAttribute("aria-expanded", "true")
    );
    expect(document.querySelector('[data-attempt="attempt-far"]')).toHaveAttribute(
      "aria-expanded",
      "true"
    );
  });

  it("Should keep the kind filter in the address and say how many events it hides", async () => {
    answer = query =>
      query.getAll("kind").length > 0
        ? eventsPageFixture({ total: 1, total_unfiltered: 4 })
        : eventsPageFixture({ total: 4, total_unfiltered: 4 });
    const { log, user, router } = await renderEvents("/cases/case-1?view=events");

    await user.click(within(log).getByRole("button", { name: /Events shown/ }));
    await user.click(await screen.findByRole("menuitemcheckbox", { name: "Failed" }));

    expect(await screen.findByText("1 of 4 events. 3 hidden by the filter.")).toBeInTheDocument();
    expect(router.state.location.search).toMatchObject({ view: "events", kind: ["failed"] });
    expect(reads.at(-1)?.getAll("kind")).toEqual(["failed"]);
  });

  it("Should name the events in the language of the reader", async () => {
    act(() => setLocalePreference("pt-BR"));
    answer = () => eventsPageFixture({ events: [signal("s", 1)] });
    serve();
    await renderCases("/cases/case-1?view=events");

    expect(await screen.findByText("1 evento em ordem de tempo")).toBeInTheDocument();
  });
});
