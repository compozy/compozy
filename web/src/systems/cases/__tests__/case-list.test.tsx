import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { handlers as profileHandlers } from "@/systems/profiles/mocks";
import { ProfilePinContext } from "@/systems/profiles/lib/profile-pin-context";
import { profileViewStore } from "@/systems/profiles/stores/profile-view-store";

import { AgentCasesLink } from "../components/agent-cases-link";
import { caseSummaryFixture, casesPageFixture, quietReadFixture } from "../mocks/case-fixtures";
import type { CasesPage } from "../types";
import { installListLayout, removeListLayout } from "./list-layout";
import { renderCases } from "./render-cases";

/** The daemon connection, as a store the mocked hook subscribes to. */
const connection = vi.hoisted(() => {
  const listeners = new Set<() => void>();
  let status: "connected" | "disconnected" = "connected";
  return {
    get: () => status,
    set(next: "connected" | "disconnected") {
      status = next;
      for (const listener of listeners) listener();
    },
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
  };
});

vi.mock("@/systems/status/hooks/use-daemon-connection-status", async () => {
  const { useSyncExternalStore } = await import("react");
  return {
    useDaemonConnectionStatus: () => useSyncExternalStore(connection.subscribe, connection.get),
  };
});

const stream = vi.hoisted(() => ({
  frame: (_caseId: string) => undefined as void,
  scopes: [] as string[],
}));

vi.mock("../adapters/case-stream", () => ({
  openCaseStream: ({
    scope,
    onChange,
  }: {
    scope: string;
    onChange: (change: { case_id: string }) => void;
  }) => {
    stream.scopes.push(scope);
    stream.frame = caseId => onChange({ case_id: caseId });
    return () => undefined;
  },
}));

const server = setupServer(
  ...profileHandlers,
  http.get("*/api/workspaces", () =>
    HttpResponse.json({ workspaces: [{ id: "workspace-1", name: "Payments" }] })
  ),
  http.get("*/api/agent-instances/quiet-check-ins", () =>
    HttpResponse.json(quietReadFixture({ agents: [] }))
  )
);

/** Every read of the list, with its query, and the answer that the next read gets. */
const reads: URLSearchParams[] = [];
let answer: (query: URLSearchParams) => CasesPage | "error" = () => casesPageFixture();

beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
afterAll(() => server.close());
const initialLocale = getLocalePreference();

beforeEach(() => {
  installListLayout();
  reads.length = 0;
  connection.set("connected");
  server.use(
    http.get("*/api/cases", ({ request }) => {
      const query = new URL(request.url).searchParams;
      reads.push(query);
      const page = answer(query);
      return page === "error"
        ? HttpResponse.json({ error: "unavailable" }, { status: 500 })
        : HttpResponse.json(page);
    })
  );
});

afterEach(() => {
  removeListLayout();
  server.resetHandlers();
  answer = () => casesPageFixture();
  act(() => setLocalePreference(initialLocale));
});

const lastRead = () => reads.at(-1);

describe("profile scope", () => {
  afterEach(() => act(() => profileViewStore.trigger.viewCleared()));

  it("Should open the list at the profile that an agent window counted", async () => {
    profileViewStore.trigger.viewChanged({ view: { kind: "aggregate" } });
    const user = userEvent.setup();
    const { router } = await renderCases("/", {
      ui: (
        <ProfilePinContext value="marketing">
          <AgentCasesLink agentName="triage" />
        </ProfilePinContext>
      ),
    });

    await user.click(await screen.findByTestId("agent-cases-link"));
    expect(await screen.findByText("Nightly build fails on the test job")).toBeInTheDocument();
    expect(reads.map(read => read.get("profile"))).toEqual(["marketing", "marketing"]);

    await user.click(screen.getAllByRole("button", { name: /remove/i })[1]!);
    await waitFor(() => expect(router.state.location.search).toEqual({ agent: ["triage"] }));
    await waitFor(() => expect(lastRead()?.get("all_profiles")).toBe("true"));
  });

  it.each([
    ["shows another profile", { kind: "profile", profile: "consulting" } as const],
    ["has no known profile yet", null],
  ])("Should count without a link while the shell %s", async (_state, view) => {
    if (view) profileViewStore.trigger.viewChanged({ view });
    await renderCases("/", {
      ui: (
        <ProfilePinContext value="marketing">
          <AgentCasesLink agentName="triage" />
        </ProfilePinContext>
      ),
    });

    expect(await screen.findByTestId("agent-cases-count")).toHaveTextContent("1 case");
    expect(screen.queryByTestId("agent-cases-link")).toBeNull();
    expect(lastRead()?.get("profile")).toBe("marketing");
  });

  it("Should ignore a profile in the address while one profile is on screen", async () => {
    profileViewStore.trigger.viewChanged({ view: { kind: "profile", profile: "marketing" } });
    await renderCases("/cases?profile=consulting");

    expect(await screen.findByText("Nightly build fails on the test job")).toBeInTheDocument();
    expect(lastRead()?.get("profile")).toBe("marketing");
  });

  it("Should read and stream the active profile, and follow a switch", async () => {
    profileViewStore.trigger.viewChanged({ view: { kind: "profile", profile: "marketing" } });
    stream.scopes.length = 0;
    await renderCases("/cases");

    expect(await screen.findByText("Nightly build fails on the test job")).toBeInTheDocument();
    expect(reads.map(read => read.get("profile"))).toEqual(["marketing"]);
    expect(stream.scopes).toEqual(["profile=marketing"]);
    expect(screen.queryByTestId("profile-owner-tag")).toBeNull();

    act(() => profileViewStore.trigger.viewChanged({ view: { kind: "aggregate" } }));

    // Every profile is on screen, so each row names its own.
    expect(await screen.findByTestId("profile-owner-tag")).toHaveTextContent("consulting");
    expect(lastRead()?.get("all_profiles")).toBe("true");
    expect(lastRead()?.has("profile")).toBe(false);
    expect(stream.scopes).toEqual(["profile=marketing", "all_profiles=true"]);
  });
});

describe("cases list states (WT-005)", () => {
  it("Should explain the first use when no case and no signal exist yet", async () => {
    answer = () => casesPageFixture({ cases: [], total: 0 });
    await renderCases("/cases");

    expect(await screen.findByText("No cases yet")).toBeInTheDocument();
    expect(screen.queryByTestId("no-work-row")).toBeNull();
    expect(screen.getByRole("link", { name: "Heartbeat sources" })).toHaveAttribute(
      "href",
      "/agents"
    );
  });

  it("Should say that the always-on agent is paused now", async () => {
    server.use(
      http.get("*/api/agent-instances/quiet-check-ins", () =>
        HttpResponse.json(
          quietReadFixture({
            agents: [
              {
                agent_instance_id: "inst-1",
                agent_name: "Watcher",
                workspace_id: "",
                profile_name: "default",
                state: "paused",
                checks_enabled: true,
              },
            ],
          })
        )
      )
    );
    await renderCases("/cases");

    expect(
      await screen.findByText("Watcher is paused. No new cases open until it runs again.")
    ).toBeInTheDocument();
  });

  it("Should say that nothing matches a search, with a way to clear it", async () => {
    answer = () => casesPageFixture({ cases: [], total: 0 });
    const user = userEvent.setup();
    const { router } = await renderCases("/cases?q=nothing");

    expect(await screen.findByText('No cases match "nothing".')).toBeInTheDocument();
    expect(lastRead()?.get("q")).toBe("nothing");
    await user.click(screen.getByRole("button", { name: "Clear filters" }));

    await waitFor(() => expect(router.state.location.search).toEqual({}));
  });

  it("Should keep the rows and say when they were read when the connection is lost", async () => {
    await renderCases("/cases");
    expect(await screen.findByText("Nightly build fails on the test job")).toBeInTheDocument();

    act(() => connection.set("disconnected"));

    expect(await screen.findByText(/Connection lost\. Last read at/)).toBeInTheDocument();
    expect(screen.getByText("Nightly build fails on the test job")).toBeInTheDocument();
  });

  it("Should keep the old rows under an error, and clear the error on a good retry", async () => {
    const user = userEvent.setup();
    const { client } = await renderCases("/cases");
    expect(await screen.findByText("Nightly build fails on the test job")).toBeInTheDocument();

    answer = () => "error";
    await act(() => client.refetchQueries({ queryKey: ["cases"] }));

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Couldn't load the cases.");
    expect(alert).toHaveTextContent(/Last read at/);
    expect(screen.getByText("Nightly build fails on the test job")).toBeInTheDocument();

    answer = () => casesPageFixture();
    await user.click(within(alert).getByRole("button", { name: "Try again" }));

    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
    expect(screen.getByText("Nightly build fails on the test job")).toBeInTheDocument();
  });

  it("Should show the daemon's total, not the number of rows read", async () => {
    answer = () => casesPageFixture({ total: 240, next_cursor: "next" });
    await renderCases("/cases");

    expect(await screen.findByText("240 cases")).toBeInTheDocument();
  });
});

describe("signals with no work started (WT-011)", () => {
  it("Should count them below the list and open the full list", async () => {
    answer = () => casesPageFixture({ no_work_total: 3 });
    const user = userEvent.setup();
    const { router } = await renderCases("/cases");

    const row = await screen.findByTestId("no-work-row");
    expect(row).toHaveTextContent("3 signals with no work started");
    expect(lastRead()?.get("stage")).toBe("worked");
    await user.click(within(row).getByRole("button", { name: "Show" }));

    await waitFor(() => expect(router.state.location.search).toEqual({ stage: "all" }));
    await waitFor(() => expect(lastRead()?.get("stage")).toBe("all"));
    expect(
      within(screen.getByTestId("no-work-row")).getByRole("button", { name: "Hide" })
    ).toBeInTheDocument();
  });

  it("Should follow the filters: the count comes from the filtered read", async () => {
    answer = query =>
      casesPageFixture({ no_work_total: query.getAll("state").includes("failed") ? 1 : 5 });
    await renderCases("/cases?state=failed");

    const row = await screen.findByTestId("no-work-row");
    expect(row).toHaveTextContent("1 signal with no work started");
    expect(lastRead()?.getAll("state")).toEqual(["failed"]);
  });

  it("Should not show the row at zero", async () => {
    await renderCases("/cases");

    expect(await screen.findByText("Nightly build fails on the test job")).toBeInTheDocument();
    expect(screen.queryByTestId("no-work-row")).toBeNull();
  });
});

describe("cases list filters", () => {
  it("Should send each filter to the daemon and remove each one on its own", async () => {
    const user = userEvent.setup();
    const { router } = await renderCases("/cases?state=failed&period=week");

    await screen.findByText("Nightly build fails on the test job");
    expect(lastRead()?.getAll("state")).toEqual(["failed"]);
    expect(lastRead()?.get("since")).toMatch(/^\d{4}-\d{2}-\d{2}T/);

    const removeButtons = screen.getAllByRole("button", { name: /remove/i });
    expect(removeButtons).toHaveLength(2);
    await user.click(removeButtons[0]!);

    await waitFor(() => expect(Object.keys(router.state.location.search)).toHaveLength(1));
  });
});

describe("cases list rows (WT-010)", () => {
  it("Should open a case from its row with a name that carries its state", async () => {
    answer = () =>
      casesPageFixture({
        cases: [
          caseSummaryFixture({
            state: "failed",
            counts: { ...caseSummaryFixture().counts, failures: 2 },
          }),
        ],
      });
    await renderCases("/cases");

    const link = await screen.findByRole("link", {
      name: /Open case: Nightly build fails on the test job.*Failed.*2 failed/,
    });
    expect(link).toHaveAttribute("href", "/cases/case-1");
  });

  it("Should speak Brazilian Portuguese in totals, rows and the no-work count", async () => {
    act(() => setLocalePreference("pt-BR"));
    answer = () => casesPageFixture({ total: 2, no_work_total: 1 });
    await renderCases("/cases");

    expect(await screen.findByText("2 casos")).toBeInTheDocument();
    expect(screen.getByTestId("no-work-row")).toHaveTextContent("1 sinal sem trabalho iniciado");
    expect(
      screen.getByRole("link", { name: /Abrir caso: Nightly build fails on the test job/ })
    ).toBeInTheDocument();
  });
});

describe("new items in the list (WT-006)", () => {
  it("Should offer the changed cases and move no row until the reader asks", async () => {
    const shown = caseSummaryFixture({ title: "First case" });
    const fresh = caseSummaryFixture({ id: "case-2", title: "Fresh case" });
    let changed = false;
    answer = query => {
      if (query.get("limit") === "1") return casesPageFixture({ cases: [fresh], total: 1 });
      return casesPageFixture({ cases: changed ? [fresh, shown] : [shown] });
    };
    const user = userEvent.setup();
    await renderCases("/cases");
    await screen.findByText("First case");

    changed = true;
    act(() => stream.frame("case-2"));

    const offer = await screen.findByRole("button", { name: "Show 1 updated case" });
    expect(screen.queryByText("Fresh case")).toBeNull();
    // The daemon counts what changed after the newest row on screen.
    expect(reads.find(query => query.get("limit") === "1")?.get("since")).toBe(
      "2026-03-10T10:20:00.001Z"
    );
    await user.click(offer);

    expect(await screen.findByText("Fresh case")).toBeInTheDocument();
  });
});

describe("a case that leaves the filter", () => {
  it("Should count the cases that left with the ones that changed", async () => {
    let finished = false;
    answer = query => {
      if (query.get("since")) return casesPageFixture({ total: 1 });
      return casesPageFixture({ total: finished ? 3 : 5 });
    };
    await renderCases("/cases?state=in_progress");
    await screen.findByText("Nightly build fails on the test job");

    finished = true;
    act(() => stream.frame("case-2"));

    expect(await screen.findByRole("button", { name: "Show 3 updated cases" })).toBeInTheDocument();
  });

  it("Should offer a refresh when a case on screen stops matching", async () => {
    const open = caseSummaryFixture({ title: "First case" });
    const done = caseSummaryFixture({ id: "case-2", title: "Finished case" });
    let finished = false;
    answer = query => {
      if (query.get("since")) return casesPageFixture({ cases: [], total: 0 });
      return finished
        ? casesPageFixture({ cases: [open], total: 1 })
        : casesPageFixture({ cases: [open, done], total: 2 });
    };
    const user = userEvent.setup();
    await renderCases("/cases?state=in_progress");
    await screen.findByText("Finished case");

    finished = true;
    act(() => stream.frame("case-2"));

    const offer = await screen.findByRole("button", { name: "Show 1 updated case" });
    expect(screen.getByText("Finished case")).toBeInTheDocument();
    await user.click(offer);

    await waitFor(() => expect(screen.queryByText("Finished case")).toBeNull());
    expect(screen.queryByRole("button", { name: "Show 1 updated case" })).toBeNull();
  });
});

describe("the way back from a case", () => {
  it("Should return to the list with the query that it had", async () => {
    const user = userEvent.setup();
    server.use(http.get("*/api/cases/:id", () => new HttpResponse(null, { status: 404 })));
    const { router } = await renderCases("/cases?q=build");
    await user.click(await screen.findByRole("link", { name: /^Open case/ }));

    await user.click(await screen.findByRole("button", { name: "Back to cases" }));

    await waitFor(() => expect(router.state.location.pathname).toBe("/cases"));
    expect(router.state.location.search).toMatchObject({ q: "build" });
  });
});
