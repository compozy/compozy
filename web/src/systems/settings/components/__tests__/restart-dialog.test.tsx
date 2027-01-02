// Suite: restart dialog and scheduled restart notice
// Invariant: a person sees what a restart does before it starts, can let it wait only where
// CompozyOS supports it, and always sees the newest state of a schedule.
// Boundary IN: the dialog, its host, the notice and the hooks that they share.
// Boundary OUT: the daemon that decides when it is idle (internal/daemon), and the menubar
// control (desktop-menubar.test.tsx).
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactElement } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { profileViewStore, resetProfileViews } from "@/systems/profiles/stores/profile-view-store";

import {
  answerScheduledRestart,
  getOpenScheduledRestart,
  getRestartImpact,
  getScheduledRestart,
  scheduleRestart,
} from "../../adapters/restart-schedule-api";
import {
  applySettingsUpdate,
  getSettingsUpdate,
  SettingsApiError,
  triggerSettingsRestart,
} from "../../adapters/settings-api";
import { settingsKeys } from "../../lib/query-keys";
import {
  restartImpactFixture,
  restartImpactManyFixture,
  restartImpactQuietFixture,
  scheduledRestartFixture,
  scheduledUpdateFixture,
} from "../../mocks/restart-fixtures";
import { settingsUpdateBothAvailableFixture } from "../../mocks/settings-update-fixture";
import { restartDialogStore } from "../../stores/restart-dialog-store";
import { resetSettingsRestartStore } from "../../stores/use-settings-restart-store";
import type { ScheduledRestart, ScheduleRestartRequest } from "../../types";
import { RestartDialogHost } from "../restart-dialog-host";
import { RestartImpactDialog } from "../restart-impact-dialog";
import { ScheduledRestartNoticeHost } from "../scheduled-restart-notice-host";

vi.mock("../../adapters/restart-schedule-api", () => ({
  answerScheduledRestart: vi.fn(),
  getOpenScheduledRestart: vi.fn(),
  getRestartImpact: vi.fn(),
  getScheduledRestart: vi.fn(),
  scheduleRestart: vi.fn(),
}));

vi.mock("../../adapters/settings-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/settings-api")>()),
  applySettingsUpdate: vi.fn(),
  getSettingsUpdate: vi.fn(),
  triggerSettingsRestart: vi.fn(),
}));

const NOW = "restart-dialog-now";
const WHEN_IDLE = "restart-dialog-when-idle";
const COMMAND_HELP =
  "CompozyOS saves the output when it can. You can run most commands again with one click. Open permission requests are canceled.";
const TURN_HELP =
  "These turns do not continue on their own. After the restart, click Continue in the session.";

function renderWithClient(ui: ReactElement) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retryDelay: 0 }, mutations: { retry: false } },
  });
  render(<QueryClientProvider client={queryClient}>{ui}</QueryClientProvider>);
  return queryClient;
}

function openDialog(action: "restart" | "update" = "restart") {
  act(() => {
    restartDialogStore.trigger.restartDialogOpened({ action });
  });
}

function showProfile(profile: string) {
  act(() => profileViewStore.trigger.viewChanged({ view: { kind: "profile", profile } }));
}

function changed(code: string) {
  return new SettingsApiError("The schedule changed", 409, undefined, code);
}

beforeEach(() => {
  vi.resetAllMocks();
  restartDialogStore.trigger.restartDialogReset();
  resetSettingsRestartStore();
  resetProfileViews();
  vi.mocked(getOpenScheduledRestart).mockResolvedValue(null);
  vi.mocked(getRestartImpact).mockResolvedValue(restartImpactFixture);
  vi.mocked(getSettingsUpdate).mockResolvedValue(settingsUpdateBothAvailableFixture);
});

describe("restart dialog", () => {
  it.each([
    { name: "this computer", error: new SettingsApiError("Not found", 404), linked: false },
    { name: "a linked computer", error: new SettingsApiError("Not found", 404), linked: true },
    {
      name: "a linked computer that the bridge refuses",
      error: changed("computer_incompatible"),
      linked: true,
    },
  ])("UT-046: Should offer no wait on an older version of $name", async ({ error, linked }) => {
    vi.mocked(getOpenScheduledRestart).mockRejectedValue(error);
    vi.mocked(getRestartImpact).mockRejectedValue(error);
    if (linked) {
      renderWithClient(
        <RestartImpactDialog
          onNow={vi.fn()}
          onOpenChange={vi.fn()}
          open
          target={{
            request: { action: "update", targets: ["runtime"] },
            computer: { id: "comp_devbox", name: "devbox" },
          }}
        />
      );
    } else {
      renderWithClient(<RestartDialogHost />);
      openDialog();
    }

    await waitFor(() => expect(screen.queryByTestId(WHEN_IDLE)).toBeNull());
    expect(screen.getByTestId(NOW)).toBeEnabled();
    expect(screen.getByTestId(NOW)).toHaveTextContent(linked ? "Update now" : "Restart now");
    if (linked) expect(screen.getByText("devbox can’t show its work yet")).toBeVisible();
  });

  it("Should list what ends, continues, comes back and waits, in that order", async () => {
    const user = userEvent.setup();
    vi.mocked(getRestartImpact).mockResolvedValue({
      ...restartImpactFixture,
      hidden: { items: 3 },
    });
    renderWithClient(<RestartDialogHost />);
    openDialog("update");

    const dialog = await screen.findByRole("dialog", { name: "Update CompozyOS to 0.5.1?" });
    await within(dialog).findByText("go test ./...");
    expect(
      within(dialog)
        .getAllByRole("heading", { level: 3 })
        .map(heading => heading.textContent)
    ).toEqual(["Ends", "Continues", "Comes back", "Waits as before"]);
    expect(dialog).toHaveTextContent("2 agents work now.");
    expect(dialog).toHaveTextContent("3 more items belong to other profiles.");
    await user.click(within(dialog).getByRole("button", { name: "About “Ends”" }));
    expect(await screen.findByRole("tooltip")).toHaveTextContent(COMMAND_HELP);
  });

  it.each([
    { name: "only turns", kinds: ["turn"], help: TURN_HELP },
    {
      name: "turns and commands",
      kinds: ["terminal", "turn"],
      help: `${COMMAND_HELP} ${TURN_HELP}`,
    },
    { name: "no turn", kinds: ["terminal"], help: COMMAND_HELP },
  ])("Should explain how to go on after $name end", async ({ kinds, help }) => {
    const user = userEvent.setup();
    const items = restartImpactFixture.items
      .slice(0, 2)
      .filter(item => kinds.includes(item.kind))
      .map(item => ({ ...item, effect: "ends" as const }));
    vi.mocked(getRestartImpact).mockResolvedValue({
      ...restartImpactFixture,
      counts: { ends: items.length, continues: 0, comes_back: 0, reopens: 0 },
      items,
    });
    renderWithClient(<RestartDialogHost />);
    openDialog();

    await user.click(await screen.findByRole("button", { name: "About “Ends”" }));
    expect((await screen.findByRole("tooltip")).textContent).toBe(help);
  });

  it("Should count the items that one answer does not list", async () => {
    const user = userEvent.setup();
    vi.mocked(getRestartImpact).mockResolvedValue(restartImpactManyFixture);
    renderWithClient(<RestartDialogHost />);
    openDialog();

    const group = await screen.findByTestId("restart-dialog-continues");
    await user.click(within(group).getByRole("button", { name: "Show 20 more" }));
    expect(within(group).getAllByRole("listitem")).toHaveLength(20);
    expect(group).toHaveTextContent("4 more items are not in this list.");
  });

  it("Should mark an item that arrives while the dialog is open", async () => {
    const queryClient = renderWithClient(<RestartDialogHost />);
    openDialog();
    await screen.findByText("go test ./...");
    expect(screen.queryByText("New")).toBeNull();

    const arrived = {
      ...restartImpactFixture.items[0]!,
      id: "term_late",
      label: "make release",
    };
    vi.mocked(getRestartImpact).mockResolvedValue({
      ...restartImpactFixture,
      counts: { ...restartImpactFixture.counts, ends: 2 },
      items: [...restartImpactFixture.items, arrived],
    });
    await act(() => queryClient.refetchQueries({ queryKey: settingsKeys.all }));

    const row = (await screen.findByText("make release")).closest("li");
    expect(row).toHaveTextContent("New");
    expect(screen.getAllByText("New")).toHaveLength(1);
    expect(
      screen.getByText("The list changed while this was open. Check what ends.")
    ).toBeVisible();
  });

  it("Should keep only the immediate choice when nothing runs", async () => {
    const user = userEvent.setup();
    vi.mocked(getRestartImpact).mockResolvedValue(restartImpactQuietFixture);
    vi.mocked(triggerSettingsRestart).mockResolvedValue({
      operation_id: "op_1",
      status: "pending",
      status_url: "/api/settings/actions/restart/op_1",
      active_session_count: 0,
    });
    renderWithClient(<RestartDialogHost />);
    openDialog();

    await screen.findByText("Nothing runs now. CompozyOS comes back in a few seconds.");
    expect(screen.queryByTestId(WHEN_IDLE)).toBeNull();
    await user.click(screen.getByTestId(NOW));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(triggerSettingsRestart).toHaveBeenCalledOnce();
  });

  it("Should still offer the wait when the check fails, and keep a refused start in view", async () => {
    const user = userEvent.setup();
    vi.mocked(getRestartImpact).mockRejectedValue(new SettingsApiError("Unavailable", 503));
    vi.mocked(applySettingsUpdate).mockRejectedValue(new Error("The release is not available"));
    renderWithClient(<RestartDialogHost />);
    await waitFor(() => expect(getSettingsUpdate).toHaveBeenCalled());
    openDialog("update");

    await screen.findByText("Couldn’t check what runs now");
    expect(screen.getByTestId(WHEN_IDLE)).toBeEnabled();
    await user.click(screen.getByTestId(NOW));
    expect(await screen.findByText("The release is not available")).toBeVisible();
    expect(screen.getByRole("dialog")).toBeVisible();
  });

  it("Should schedule the update with the targets on offer", async () => {
    const user = userEvent.setup();
    vi.mocked(scheduleRestart).mockResolvedValue(scheduledUpdateFixture);
    renderWithClient(<RestartDialogHost />);
    openDialog("update");
    await screen.findByText("go test ./...");

    await user.click(screen.getByTestId(WHEN_IDLE));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(vi.mocked(scheduleRestart).mock.calls[0]?.[1]).toEqual({
      action: "update",
      targets: ["runtime", "app"],
    });
    expect(applySettingsUpdate).not.toHaveBeenCalled();
  });

  it("Should accept the wait that another device already started", async () => {
    const user = userEvent.setup();
    vi.mocked(scheduleRestart).mockRejectedValue(changed("restart_already_scheduled"));
    renderWithClient(<RestartDialogHost />);
    openDialog();
    await screen.findByText("go test ./...");

    vi.mocked(getOpenScheduledRestart).mockResolvedValue(scheduledRestartFixture);
    await user.click(screen.getByTestId(WHEN_IDLE));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("Should use a waiting update that installs all that the dialog offers", async () => {
    const user = userEvent.setup();
    const onNow = vi.fn();
    const onWaiting = vi.fn();
    const waiting: ScheduledRestart = { ...scheduledUpdateFixture, targets: ["runtime", "app"] };
    vi.mocked(getOpenScheduledRestart).mockResolvedValue(waiting);
    vi.mocked(answerScheduledRestart).mockResolvedValue({ ...waiting, immediate: true });
    renderWithClient(
      <RestartImpactDialog
        onNow={onNow}
        onOpenChange={vi.fn()}
        onWaiting={onWaiting}
        open
        target={{ request: { action: "update", targets: ["runtime"] } }}
      />
    );
    await screen.findByText("go test ./...");

    await user.click(screen.getByTestId(WHEN_IDLE));
    expect(onWaiting).toHaveBeenCalledExactlyOnceWith(waiting);
    await user.click(screen.getByTestId(NOW));
    await waitFor(() => expect(answerScheduledRestart).toHaveBeenCalledOnce());
    expect(vi.mocked(answerScheduledRestart).mock.calls[0]?.slice(1, 3)).toEqual([
      waiting,
      "restart_now",
    ]);
    expect(scheduleRestart).not.toHaveBeenCalled();
    expect(onNow).not.toHaveBeenCalled();
  });

  it.each<{ name: string; request: ScheduleRestartRequest }>([
    { name: "the runtime", request: { action: "update", targets: ["runtime"] } },
    { name: "parts that are not known yet", request: { action: "update" } },
  ])("Should not take a waiting app update for an update of $name", async ({ request }) => {
    const user = userEvent.setup();
    const onNow = vi.fn().mockResolvedValue(undefined);
    const onWaiting = vi.fn();
    vi.mocked(getOpenScheduledRestart).mockResolvedValue({
      ...scheduledUpdateFixture,
      targets: ["app"],
    });
    vi.mocked(scheduleRestart).mockRejectedValue(changed("restart_already_scheduled"));
    renderWithClient(
      <RestartImpactDialog
        onNow={onNow}
        onOpenChange={vi.fn()}
        onWaiting={onWaiting}
        open
        target={{ request }}
      />
    );
    await screen.findByText("go test ./...");

    await user.click(screen.getByTestId(WHEN_IDLE));
    expect(await screen.findByRole("alert")).toHaveTextContent("The schedule changed");
    expect(onWaiting).not.toHaveBeenCalled();
    await user.click(screen.getByTestId(NOW));
    await waitFor(() => expect(onNow).toHaveBeenCalledOnce());
    expect(answerScheduledRestart).not.toHaveBeenCalled();
  });

  it("Should mark nothing as new when another profile comes into view", async () => {
    showProfile("default");
    const [item] = restartImpactFixture.items;
    if (!item) throw new Error("No impact item");
    vi.mocked(getRestartImpact).mockImplementation(async (_computer, scope) =>
      scope.profile === "marketing"
        ? { ...restartImpactFixture, items: [{ ...item, id: "term_other", label: "hugo serve" }] }
        : restartImpactFixture
    );
    renderWithClient(<RestartDialogHost />);
    openDialog();
    await screen.findByText("go test ./...");

    showProfile("marketing");
    expect(await screen.findByText("hugo serve")).toBeVisible();
    expect(screen.queryByText("go test ./...")).toBeNull();
    expect(screen.queryByText("New")).toBeNull();
  });
});

describe("scheduled restart notice", () => {
  const asking = {
    ...scheduledUpdateFixture,
    state: "asking" as const,
    requested_at: "2027-01-01T14:02:00Z",
    ask_at: "2027-01-01T15:02:04Z",
  };

  it("Should stay silent while the restart waits", async () => {
    vi.mocked(getOpenScheduledRestart).mockResolvedValue(scheduledUpdateFixture);
    const queryClient = renderWithClient(<ScheduledRestartNoticeHost />);
    await waitFor(() => expect(queryClient.isFetching()).toBe(0));
    expect(screen.queryByTestId("scheduled-restart-notice")).toBeNull();
  });

  it("Should ask after one hour in the language of the person", async () => {
    vi.mocked(getOpenScheduledRestart).mockResolvedValue(asking);
    renderWithClient(<ScheduledRestartNoticeHost />);
    const notice = await screen.findByTestId("scheduled-restart-notice");
    expect(notice).toHaveTextContent("The update has waited for 1 hour");
    expect(notice).toHaveTextContent(
      "“Fix the coupon rounding” and “Translate the update page” still run."
    );

    const previous = getLocalePreference();
    try {
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(notice).toHaveTextContent("A atualização espera há 1 hora");
      expect(within(notice).getByRole("button", { name: "Continuar esperando" })).toBeEnabled();
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should show the new state when another device answered first", async () => {
    const user = userEvent.setup();
    vi.mocked(getOpenScheduledRestart).mockResolvedValue(asking);
    renderWithClient(<ScheduledRestartNoticeHost />);
    const keepWaiting = await screen.findByRole("button", { name: "Keep waiting" });

    vi.mocked(answerScheduledRestart).mockRejectedValue(changed("schedule_changed"));
    vi.mocked(getOpenScheduledRestart).mockResolvedValue(null);
    vi.mocked(getScheduledRestart).mockResolvedValue({
      ...asking,
      revision: 2,
      state: "canceled",
    });
    await user.click(keepWaiting);

    expect(await screen.findByText("The update was canceled somewhere else")).toBeVisible();
    expect(screen.queryByRole("alert")).toBeNull();
    await user.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByTestId("scheduled-restart-notice")).toBeNull();
  });

  it("Should keep a late answer out of the profile that came into view", async () => {
    const user = userEvent.setup();
    showProfile("default");
    vi.mocked(getOpenScheduledRestart).mockImplementation(async (_computer, scope) =>
      scope.profile === "marketing" ? { ...asking, waits_for: [], hidden: { items: 2 } } : asking
    );
    let reply = (_schedule: ScheduledRestart) => {};
    vi.mocked(answerScheduledRestart).mockImplementation(
      () =>
        new Promise(resolve => {
          reply = resolve;
        })
    );
    renderWithClient(<ScheduledRestartNoticeHost />);
    await user.click(await screen.findByRole("button", { name: "Keep waiting" }));

    showProfile("marketing");
    expect(
      await screen.findByText("CompozyOS is not idle yet. Without an answer, it keeps waiting.")
    ).toBeVisible();
    expect(screen.getByRole("button", { name: "Keep waiting" })).toBeDisabled();
    await act(async () => reply({ ...asking, revision: 2, state: "waiting" }));

    await waitFor(() => expect(screen.getByRole("button", { name: "Keep waiting" })).toBeEnabled());
    expect(
      screen.getByText("CompozyOS is not idle yet. Without an answer, it keeps waiting.")
    ).toBeVisible();
    showProfile("default");
    expect(screen.queryByTestId("scheduled-restart-notice")).toBeNull();
  });

  it("Should say nothing about a cancel that the person chose here", async () => {
    const user = userEvent.setup();
    vi.mocked(getOpenScheduledRestart).mockResolvedValue(asking);
    vi.mocked(answerScheduledRestart).mockResolvedValue({ ...asking, state: "canceled" });
    renderWithClient(<ScheduledRestartNoticeHost />);

    await user.click(await screen.findByRole("button", { name: "Cancel the update" }));
    await waitFor(() => expect(screen.queryByTestId("scheduled-restart-notice")).toBeNull());
    expect(vi.mocked(answerScheduledRestart).mock.calls[0]?.slice(1, 3)).toEqual([
      asking,
      "cancel",
    ]);
  });

  it("Should explain a failed update and offer the dialog again", async () => {
    const user = userEvent.setup();
    vi.mocked(getOpenScheduledRestart).mockResolvedValue({
      ...scheduledUpdateFixture,
      state: "failed",
      failure: "update_failed",
    });
    renderWithClient(
      <>
        <ScheduledRestartNoticeHost />
        <RestartDialogHost />
      </>
    );
    const notice = await screen.findByRole("alert");
    expect(notice).toHaveTextContent("The update didn’t finish");
    expect(notice).toHaveTextContent("CompozyOS couldn’t install the new version.");

    await user.click(within(notice).getByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("dialog")).toBeVisible();
    expect(screen.queryByTestId("scheduled-restart-notice")).toBeNull();
  });
});
