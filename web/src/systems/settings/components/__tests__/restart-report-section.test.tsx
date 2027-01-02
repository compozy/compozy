// Suite: restart report in Settings › General
// Invariant: a person sees what the last restart left open and what it settled, can continue all
// of it from one place, and a part that fails stays open with its reason. One profile never shows
// the work of another one.
// Boundary IN: the section, its hooks and its texts.
// Boundary OUT: the daemon that writes the report (internal/daemon), the requests
// (settings-api.test.ts) and the notice that opens it (use-menubar-attention-selection.test.tsx).
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { profilesListOptions } from "@/systems/profiles";
import { defaultProfileFixture, marketingProfileFixture } from "@/systems/profiles/mocks/fixtures";
import { profileViewStore, resetProfileViews } from "@/systems/profiles/stores/profile-view-store";
import type { ProfileView } from "@/systems/profiles/types";
import {
  continueInterruptedSession,
  type ContinueInterruptedResult,
} from "@/systems/session/adapters/session-restart-api";
import { TerminalApiError } from "@/systems/terminal/adapters/terminal-api-http";
import { runTerminalAgain } from "@/systems/terminal/adapters/terminal-runs-api";
import { DEV_SERVER_TERMINAL } from "@/systems/terminal/mocks/terminal-fixtures";

import {
  continueDaemonRestart,
  getDaemonRestart,
  listDaemonRestarts,
} from "../../adapters/restart-report-api";
import { SettingsApiError } from "../../adapters/settings-api";
import type { RestartReportTarget } from "../../lib/restart-notice-target";
import {
  earlierRestartsFixture,
  restartOpenTurnFixture,
  restartReportFixture,
  restartReportManyItemsFixture,
  restartReportOpenItemsFixture,
  restartReportSettledItemsFixture,
} from "../../mocks/restart-report-fixtures";
import type { RestartReport, RestartScope } from "../../types";
import { RestartReportSection } from "../restart-report-section";

const jumpToSession = vi.hoisted(() => vi.fn());

vi.mock("@/systems/os/hooks/use-attention-jump", () => ({
  useAttentionJump: () => jumpToSession,
}));
vi.mock("@/systems/session/adapters/session-restart-api", () => ({
  continueInterruptedSession: vi.fn(),
}));
vi.mock("@/systems/terminal/adapters/terminal-runs-api", () => ({ runTerminalAgain: vi.fn() }));
vi.mock("../../adapters/restart-report-api", () => ({
  continueDaemonRestart: vi.fn(),
  getDaemonRestart: vi.fn(),
  listDaemonRestarts: vi.fn(),
}));

/** The daemon keeps these restarts, newest first. */
function keepRestarts(...reports: RestartReport[]) {
  vi.mocked(listDaemonRestarts).mockResolvedValue(reports);
  vi.mocked(getDaemonRestart).mockImplementation(async (_computer, id) => {
    const report = reports.find(candidate => candidate.id === id);
    if (!report) throw new SettingsApiError("Not found", 404);
    return report;
  });
}

function showView(next: ProfileView) {
  act(() => profileViewStore.trigger.viewChanged({ view: next }));
}

function renderReport(target?: RestartReportTarget) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retryDelay: 0 }, mutations: { retry: false } },
  });
  queryClient.setQueryData(profilesListOptions().queryKey, [
    defaultProfileFixture,
    marketingProfileFixture,
  ]);
  const section = (next?: RestartReportTarget) => (
    <QueryClientProvider client={queryClient}>
      <RestartReportSection target={next} />
    </QueryClientProvider>
  );
  const { rerender, unmount } = render(section(target));
  return { open: (next: RestartReportTarget) => rerender(section(next)), leave: unmount };
}

async function rowOf(label: string): Promise<HTMLElement> {
  const row = (await screen.findByText(label)).closest("li");
  if (!row) throw new Error(`No row for ${label}`);
  return row;
}

beforeEach(() => {
  vi.resetAllMocks();
  resetProfileViews();
});

describe("restart report", () => {
  it("Should lead with what needs a person, also from an earlier restart, and fold the rest", async () => {
    const user = userEvent.setup();
    keepRestarts(
      restartReportFixture([...restartReportOpenItemsFixture, ...restartReportSettledItemsFixture])
    );
    renderReport();

    const open = await screen.findByRole("list", { name: "Needs you" });
    expect(
      within(open)
        .getAllByRole("listitem")
        .map(item => within(item).queryByRole("button")?.getAttribute("aria-label"))
    ).toEqual([
      "Continue: Import orders from CSV",
      "Open session: Rename the billing module",
      "Run again: stripe listen",
      "Continue: Search by order number",
    ]);
    expect(await rowOf("Search by order number")).toHaveTextContent("at 18:21");
    expect(await rowOf("stripe listen")).toHaveTextContent("Another process uses its port.");
    // A command never counts as work that Continue all can continue.
    expect(screen.getByRole("button", { name: "Continue all 2" })).toBeVisible();
    expect(await rowOf("Import orders from CSV")).not.toHaveTextContent("at 15:02");
    expect(screen.getByTestId("settings-restart-last")).toHaveTextContent("Updated to 0.15.0");

    await user.click(
      screen.getByRole("button", {
        name: "2 continued, 1 came back, 2 wait as before, 1 ended",
      })
    );
    expect(await rowOf("go test ./...")).toHaveTextContent("Ended");
  });

  it("Should continue all with one request for each profile and keep the failed part open", async () => {
    const user = userEvent.setup();
    const mine = restartOpenTurnFixture("mine", "Import orders from CSV");
    const refused = restartOpenTurnFixture("refused", "Flaky checkout spec");
    const other = restartOpenTurnFixture("other", "Spring campaign", {
      profile_id: marketingProfileFixture.id,
    });
    keepRestarts(restartReportFixture([mine, refused, other]));
    vi.mocked(continueDaemonRestart).mockImplementation(async (_computer, _id, profile) => {
      if (profile === marketingProfileFixture.name) throw new Error("No connection");
      keepRestarts(restartReportFixture([{ ...mine, outcome: "continued" }, refused, other]));
      return [
        { session_id: "sess_mine", interruption_id: "int_mine", status: "continuing" },
        {
          session_id: "sess_refused",
          interruption_id: "int_refused",
          status: "refused",
          reason: "directory_missing",
        },
      ];
    });
    renderReport();

    await user.click(await screen.findByRole("button", { name: "Continue all 3" }));

    expect(await screen.findByText(/CompozyOS did not reply\. Try again\./u)).toBeVisible();
    expect(vi.mocked(continueDaemonRestart).mock.calls.map(call => call.slice(1))).toEqual([
      ["rst-9f2c10", defaultProfileFixture.name],
      ["rst-9f2c10", marketingProfileFixture.name],
    ]);
    const started = await rowOf("Import orders from CSV");
    expect(started).toHaveTextContent("Running");
    expect(within(started).queryByRole("button")).toBeNull();
    expect(await rowOf("Flaky checkout spec")).toHaveTextContent("Did not start");
    expect(screen.getByRole("button", { name: "Continue: Flaky checkout spec" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Continue: Spring campaign" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Continue all 2" })).toBeEnabled();
    expect(screen.getByRole("status")).toHaveTextContent("2 did not start");
  });

  it("Should show the current state when another client settled the turn first", async () => {
    const user = userEvent.setup();
    const turn = restartOpenTurnFixture("mine", "Import orders from CSV", {
      reason: "continuation_failed",
    });
    keepRestarts(restartReportFixture([turn]));
    vi.mocked(continueInterruptedSession).mockImplementation(async () => {
      keepRestarts(restartReportFixture([{ ...turn, outcome: "continued", can_continue: false }]));
      return { status: "settled" };
    });
    renderReport();

    // The row has the button, so it does not send the operator to the session.
    expect(await rowOf("Import orders from CSV")).toHaveTextContent("The last attempt failed");
    expect(screen.queryByRole("button", { name: /^Continue all/u })).toBeNull();
    await user.click(screen.getByRole("button", { name: "Continue: Import orders from CSV" }));

    expect(await screen.findByRole("button", { name: "1 continued" })).toBeVisible();
    expect(screen.queryByRole("list", { name: "Needs you" })).toBeNull();
  });

  it.each(["before", "after"])(
    "Should leave the click and the open rows behind when the reply comes %s a profile switch",
    async replyTime => {
      const user = userEvent.setup();
      const mine = restartOpenTurnFixture("mine", "Import orders from CSV");
      let other = restartOpenTurnFixture("other", "Spring campaign", {
        profile_id: marketingProfileFixture.id,
      });
      const reportFor = (scope: RestartScope) =>
        restartReportFixture(scope.all_profiles ? [mine, other] : [mine]);
      vi.mocked(listDaemonRestarts).mockImplementation(async (_computer, scope) => [
        reportFor(scope),
        ...earlierRestartsFixture,
      ]);
      vi.mocked(getDaemonRestart).mockImplementation(
        async (_computer, id, scope) =>
          earlierRestartsFixture.find(restart => restart.id === id) ?? reportFor(scope)
      );
      let reply = (_result: ContinueInterruptedResult) => {};
      vi.mocked(continueInterruptedSession).mockImplementation(
        () =>
          new Promise(resolve => {
            reply = result => {
              other = { ...other, outcome: "continued", can_continue: false };
              resolve(result);
            };
          })
      );
      const earlier = () => screen.getByRole("button", { name: /The system stopped CompozyOS/u });

      showView({ kind: "profile", profile: defaultProfileFixture.name });
      renderReport();
      expect(await rowOf("Import orders from CSV")).toBeVisible();
      showView({ kind: "aggregate" });
      await user.click(await screen.findByRole("button", { name: "Continue: Spring campaign" }));
      await user.click(earlier());
      expect(earlier()).toHaveAttribute("aria-expanded", "true");
      if (replyTime === "before") {
        await act(async () => reply({ status: "continuing" }));
        await waitFor(() =>
          expect(screen.getByText("Spring campaign").closest("li")).toHaveTextContent("Running")
        );
      }

      // The report of this profile is in the cache, so it shows at once.
      showView({ kind: "profile", profile: defaultProfileFixture.name });
      expect(screen.getByText("Import orders from CSV")).toBeVisible();
      expect(screen.queryByText("Spring campaign")).toBeNull();
      expect(earlier()).toHaveAttribute("aria-expanded", "false");
      if (replyTime === "after") {
        const reads = vi.mocked(getDaemonRestart).mock.calls.length;
        await act(async () => reply({ status: "continuing" }));
        await waitFor(() =>
          expect(vi.mocked(getDaemonRestart).mock.calls.length).toBeGreaterThan(reads)
        );
        expect(screen.queryByText("Spring campaign")).toBeNull();
        expect(screen.getByRole("status")).toBeEmptyDOMElement();
      }
    }
  );

  it("Should keep Run again with the reason when the command does not start", async () => {
    const user = userEvent.setup();
    keepRestarts(restartReportFixture(restartReportOpenItemsFixture));
    vi.mocked(runTerminalAgain).mockRejectedValue(
      new TerminalApiError("The profile has too many terminals", 409, "terminal_limit_reached")
    );
    renderReport();

    await user.click(await screen.findByRole("button", { name: "Run again: stripe listen" }));

    expect(await screen.findByText(/The profile has too many terminals/u)).toBeVisible();
    expect(screen.getByRole("button", { name: "Run again: stripe listen" })).toBeEnabled();
    expect(runTerminalAgain).toHaveBeenCalledExactlyOnceWith("ws_payments", "term_stripe", 2, {
      profile: defaultProfileFixture.name,
    });
  });

  it("Should run a command of User scope again and show that it runs", async () => {
    const user = userEvent.setup();
    // The daemon omits the workspace of a User terminal.
    const ofUser = restartReportOpenItemsFixture
      .filter(({ id }) => id === "term_stripe")
      .map(item => ({ ...item, workspace_id: undefined, workspace_name: undefined }));
    keepRestarts(restartReportFixture(ofUser));
    vi.mocked(runTerminalAgain).mockResolvedValue(DEV_SERVER_TERMINAL);
    renderReport();

    await user.click(await screen.findByRole("button", { name: "Run again: stripe listen" }));

    const open = screen.getByRole("list", { name: "Needs you" });
    expect(await within(open).findByText("Running")).toBeVisible();
    expect(runTerminalAgain).toHaveBeenCalledExactlyOnceWith("@user", "term_stripe", 2, {
      profile: defaultProfileFixture.name,
    });
  });

  it("Should keep a command that runs again in its place, and then settle it in the next report", async () => {
    const user = userEvent.setup();
    const blocked = restartReportOpenItemsFixture.filter(({ kind }) => kind === "terminal");
    // The daemon keeps the reason of the restart after the command runs again.
    const running = blocked.map(item => ({ ...item, run: 3, can_run_again: false }));
    keepRestarts(restartReportFixture(blocked));
    vi.mocked(runTerminalAgain).mockImplementation(async () => {
      keepRestarts(restartReportFixture(running));
      return DEV_SERVER_TERMINAL;
    });
    const { leave } = renderReport();

    await user.click(await screen.findByRole("button", { name: "Run again: stripe listen" }));
    const open = screen.getByRole("list", { name: "Needs you" });
    expect(await within(open).findByText("Running")).toBeVisible();

    leave();
    renderReport();
    expect(await screen.findByRole("button", { name: "1 ended" })).toBeVisible();
    expect(screen.queryByRole("list", { name: "Needs you" })).toBeNull();
  });

  it("Should follow the report when CompozyOS starts the command before the click", async () => {
    const user = userEvent.setup();
    const blocked = restartReportOpenItemsFixture.filter(({ kind }) => kind === "terminal");
    keepRestarts(restartReportFixture(blocked));
    vi.mocked(runTerminalAgain).mockImplementation(async () => {
      keepRestarts(
        restartReportFixture(
          blocked.map(item => ({ ...item, outcome: "pending", reason: "", can_run_again: false }))
        )
      );
      throw new TerminalApiError("Not available", 409, "run_again_unavailable", {
        reason: "relaunch_active",
      });
    });
    renderReport();

    await user.click(await screen.findByRole("button", { name: "Run again: stripe listen" }));

    expect(await screen.findByText(/1 item is still starting\./u)).toBeVisible();
    expect(screen.queryByRole("list", { name: "Needs you" })).toBeNull();
  });

  it("Should fold a command that ended for a reason that needs nobody", async () => {
    const blocked = restartReportOpenItemsFixture.filter(({ kind }) => kind === "terminal");
    const quiet = ["operator_stop", "disabled", "session_unavailable", "expired", "crash_loop", ""];
    keepRestarts(
      restartReportFixture(
        blocked.flatMap(item => quiet.map(reason => ({ ...item, id: `term_${reason}`, reason })))
      )
    );
    renderReport();

    expect(await screen.findByRole("button", { name: "6 ended" })).toBeVisible();
    expect(screen.queryByRole("list", { name: "Needs you" })).toBeNull();
  });

  it("Should open the session of a turn that cannot continue here", async () => {
    const user = userEvent.setup();
    keepRestarts(restartReportFixture(restartReportOpenItemsFixture));
    renderReport();

    await user.click(
      await screen.findByRole("button", { name: "Open session: Rename the billing module" })
    );
    expect(jumpToSession).toHaveBeenCalledExactlyOnceWith({
      sessionId: "sess_billing",
      workspaceId: "ws_billing",
      reuseSessionWindow: true,
    });
  });

  it("Should name a process that survived, and keep other scopes and raw codes out", async () => {
    const user = userEvent.setup();
    const turn = restartOpenTurnFixture("mine", "Import orders from CSV", {
      reason: "code_from_a_newer_daemon",
    });
    keepRestarts(
      restartReportFixture(
        [
          turn,
          { ...turn, id: "4242", kind: "process", outcome: "continued", label: "node server.js" },
          { ...turn, id: "4243", kind: "process", outcome: "continued", label: "" },
        ],
        { hidden: { items: 3 } }
      )
    );
    renderReport();

    await user.click(await screen.findByRole("button", { name: "2 processes still run" }));
    expect(await rowOf("node server.js")).toHaveTextContent("PID 4242");
    expect(await rowOf("Background process")).toHaveTextContent("PID 4243");
    expect(screen.queryByText(/code_from_a_newer_daemon/u)).toBeNull();
    expect(screen.getByTestId("settings-restart-hidden")).toHaveTextContent("3");
  });

  it("Should show every item that needs a person after Show more", async () => {
    const user = userEvent.setup();
    const extra = ["first", "second", "third"].map(id => restartOpenTurnFixture(id, `Extra ${id}`));
    keepRestarts(restartReportFixture([...restartReportManyItemsFixture, ...extra]));
    renderReport();

    const open = await screen.findByRole("list", { name: "Needs you" });
    expect(within(open).getAllByRole("listitem")).toHaveLength(12);
    await user.click(screen.getByRole("button", { name: "Show 2 more" }));
    expect(within(open).getAllByRole("listitem")).toHaveLength(14);
  });

  it("Should say that agents still start, without an action for them", async () => {
    keepRestarts(
      restartReportFixture([
        restartOpenTurnFixture("one", "Import orders from CSV", {
          outcome: "pending",
          can_continue: false,
        }),
      ])
    );
    renderReport();

    expect(await screen.findByText(/1 agent is still starting\./u)).toBeVisible();
    expect(screen.queryByText("Nothing was interrupted")).toBeNull();
    expect(screen.queryByRole("button")).toBeNull();
  });

  it.each([
    { cause: "signal", title: "The system stopped CompozyOS" },
    { cause: "", title: "Restarted" },
  ])("Should say $title when a system stop has the cause '$cause'", async ({ cause, title }) => {
    keepRestarts(
      restartReportFixture([], {
        kind: "system",
        cause,
        from_version: undefined,
        to_version: undefined,
      })
    );
    renderReport();

    expect(await screen.findByTestId("settings-restart-last")).toHaveTextContent(
      `${title} today at 15:02`
    );
  });

  it("Should open an earlier restart with only its own items", async () => {
    const user = userEvent.setup();
    const foreign = restartOpenTurnFixture("foreign", "Older open work", {
      restart_id: "rst-older",
    });
    const [system, ...older] = earlierRestartsFixture;
    if (!system) throw new Error("No earlier restart");
    keepRestarts(
      restartReportFixture([]),
      { ...system, items: [foreign, ...system.items] },
      ...older
    );
    renderReport();

    await user.click(await screen.findByRole("button", { name: /The system stopped CompozyOS/u }));
    expect(await rowOf("pnpm build")).toHaveTextContent("Ended");
    expect(screen.queryByText("Older open work")).toBeNull();
    // Nothing was interrupted at that time, so there is nothing to open.
    expect(screen.getByText("Restarted to apply settings")).toBeVisible();
    expect(screen.queryByRole("button", { name: /Restarted to apply settings/u })).toBeNull();
  });

  it("Should put the focus on the restart of a notice, once for each notice", async () => {
    keepRestarts(restartReportFixture([]), ...earlierRestartsFixture);
    const page = renderReport({ restartId: "rst-7d0e55", visit: "notice-1" });

    expect(await rowOf("pnpm build")).toBeVisible();
    await waitFor(() =>
      expect(screen.getByRole("button", { name: /The system stopped CompozyOS/u })).toHaveFocus()
    );

    // A notice of an earlier version names no restart, so it opens the newest one.
    page.open({ visit: "notice-2" });
    await waitFor(() =>
      expect(document.activeElement).toHaveAttribute("data-restart-id", "rst-9f2c10")
    );
  });

  it("Should offer a new try when the restarts do not load, and say when there are none", async () => {
    const user = userEvent.setup();
    vi.mocked(listDaemonRestarts).mockRejectedValue(new SettingsApiError("Not available", 400));
    renderReport();

    expect(await screen.findByRole("alert")).toHaveTextContent("The restarts did not load.");
    keepRestarts();
    await user.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("CompozyOS has not restarted yet.")).toBeVisible();
  });
});
