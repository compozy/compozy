// Suite: Continue on another computer — views, and the wiring of **Open there**.
// Invariant: each move surface renders the state its props describe and hands back exactly what
// the operator reviewed: an unselectable row never submits, the divider names both computers, the
// moved banner keeps only actions that can work, the card's list selects through its radio group,
// the release dialog confirms the digest on screen and re-arms after a stale refresh, and the
// writers review marks what is new. The move of an always-on agent shows its plan, links each
// blocker to the place that ends it, cancels only before the confirmation, and restores a copy only
// when the other computer left the account. **Open there** opens what the other computer has: a
// main session, or the pause with one explicit resume.
// Owning layer: the pure views in `components/session-move-*` and `components/agent-move/`. Only
// **Open there** runs with its hooks and adapters, and the network is its boundary.
// Canonical suite: this file. Read models live in lib/__tests__/session-move.test.ts.
import { LocaleProvider } from "@compozy/i18n/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { toast, UIProvider } from "@compozy/ui";

import { agentInstanceFixture } from "@/systems/agent/mocks";
import { computersListOptions, remoteStatusOptions } from "@/systems/computers";
import { DEFAULT_COMPUTERS_LIST, DEFAULT_REMOTE_STATUS } from "@/systems/computers/mocks/handlers";

import {
  MOVE_CAPTURE,
  MOVE_DEVBOX_COMPUTER,
  MOVE_MACBOOK,
  MOVE_RELEASE_DIGEST,
  MOVE_RELEASE_DIGEST_STALE,
  MOVE_RELEASE_FILES,
  MOVE_RELEASE_FILES_STALE,
  MOVE_RELEASE_PATH,
  MOVE_RELEASE_SIZE,
  MOVE_TARGET_DEVBOX,
  MOVE_TARGET_DEVBOX_DEFAULT,
  MOVE_TARGET_OFFLINE,
  MOVE_TARGET_STUDIO,
  MOVE_TARGETS_FLEET,
  MOVE_WRITERS_CHANGED,
} from "../../mocks/session-move-fixtures";
import {
  AGENT_MOVE_BLOCKED,
  AGENT_MOVE_CANCELED,
  AGENT_MOVE_COPYING,
  AGENT_MOVE_DEFINITION,
  AGENT_MOVE_DONE,
  AGENT_MOVE_ELSEWHERE,
  AGENT_MOVE_FAILED,
  AGENT_MOVE_LOST,
  AGENT_MOVE_MAIN,
  AGENT_MOVE_NAME,
  AGENT_MOVE_NO_ANSWER,
  AGENT_MOVE_PLAN,
  AGENT_MOVE_PREPARED,
  agentMoveFixture,
} from "../../mocks/agent-move-fixtures";
import { agentMoveNotice, agentMoveRow } from "../../lib/agent-move-copy";
import { closeAgentMoveDialog } from "../../hooks/use-agent-move-dialog-store";
import { primarySessionFixture } from "../../testing";
import type { SessionMoveNote, SessionMoveRequestStatus } from "../../lib/session-move-view";
import {
  AgentMoveDialogView,
  type AgentMoveDialogViewProps,
} from "../agent-move/agent-move-dialog-view";
import {
  AgentMoveElsewhereView,
  AgentMoveRestoreView,
  AgentMoveUnfinishedView,
} from "../agent-move/agent-move-restore-view";
import { AgentMoveHost } from "../agent-move/agent-move-host";
import { AgentMoveRow } from "../agent-move/agent-move-row";
import { AgentMoveRowView } from "../agent-move/agent-move-row-view";
import { SessionMoveWritersReview } from "../session-move-dialog-parts";
import { SessionMoveDivider } from "../session-move-divider";
import { SessionMoveReleaseBlock } from "../session-move-release-block";
import { SessionMoveRequestCardView } from "../session-move-request-card-view";
import { SessionMoveTargetList } from "../session-move-target-list";
import {
  SessionMoveToComputerDialogView,
  type SessionMoveToComputerDialogViewProps,
} from "../session-move-to-computer-dialog-view";
import { SessionMovedBanner, type SessionMovedBannerProps } from "../session-moved-banner";
import {
  SessionReleaseCheckoutDialogView,
  type SessionReleaseCheckoutDialogViewProps,
} from "../session-release-checkout-dialog-view";

const mockNavigate = vi.hoisted(() => vi.fn());

vi.mock("@tanstack/react-router", async importOriginal => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useNavigate: () => mockNavigate,
}));

function withUI(node: ReactNode) {
  return render(
    <UIProvider reducedMotion="never" skipAnimations>
      {node}
    </UIProvider>
  );
}

function renderDialog(overrides: Partial<SessionMoveToComputerDialogViewProps> = {}) {
  const onSubmit = vi.fn();
  withUI(
    <SessionMoveToComputerDialogView
      capture={MOVE_CAPTURE}
      onOpenChange={vi.fn()}
      onSelect={vi.fn()}
      onSubmit={onSubmit}
      open
      phase="choose"
      primaryLabel="Move to devbox"
      selectedId={MOVE_TARGET_DEVBOX_DEFAULT.computerId}
      source={MOVE_MACBOOK}
      targets={[MOVE_TARGET_DEVBOX_DEFAULT, MOVE_TARGET_OFFLINE]}
      {...overrides}
    />
  );
  return { onSubmit };
}

describe("UT-062: move dialog view", () => {
  it("Should lock the destination profile during submission", () => {
    renderDialog({
      pending: true,
      profile: {
        value: "dev",
        options: [
          { id: "dev", name: "Development" },
          { id: "qa", name: "QA" },
        ],
        onChange: vi.fn(),
      },
    });
    expect(screen.getByRole("combobox", { name: /Profile on/ })).toBeDisabled();
  });

  it("Should submit a selectable computer", () => {
    const { onSubmit } = renderDialog();
    fireEvent.click(screen.getByTestId("session-move-submit"));
    expect(onSubmit).toHaveBeenCalledOnce();
  });

  it("Should show why every destination refused the move before the picker opens", () => {
    const onRetryPreflight = vi.fn();
    const refusal = "The computers don’t share enough Git history.";
    const { onSubmit } = renderDialog({
      selectedId: null,
      targets: [{ ...MOVE_TARGET_DEVBOX, refusal }, MOVE_TARGET_OFFLINE],
      onRetryPreflight,
    });
    const reasons = within(screen.getByTestId("session-move-destination")).getByRole("alert");
    expect(reasons).toHaveTextContent(MOVE_TARGET_DEVBOX.name);
    expect(reasons).toHaveTextContent(refusal);
    expect(reasons).toHaveTextContent("workstation is offline");
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(onRetryPreflight).toHaveBeenCalledOnce();
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it("Should not submit while an offline row is selected", () => {
    const { onSubmit } = renderDialog({
      selectedId: MOVE_TARGET_OFFLINE.computerId,
      primaryLabel: "Move",
    });
    const submit = screen.getByTestId("session-move-submit");
    expect(submit).toBeDisabled();
    fireEvent.click(submit);
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it("Should show the empty state with Open Computers when no other computer is linked", () => {
    const onOpenComputers = vi.fn();
    renderDialog({ targets: [], selectedId: null, primaryLabel: "Move", onOpenComputers });
    const empty = screen.getByTestId("session-move-empty");
    expect(empty).toHaveTextContent("No other computer");
    fireEvent.click(within(empty).getByRole("button", { name: "Open Computers" }));
    expect(onOpenComputers).toHaveBeenCalledOnce();
    expect(screen.getByTestId("session-move-submit")).toBeDisabled();
  });

  it("Should show the derived branch and the runtime fallback for the chosen computer", () => {
    renderDialog({
      notes: [
        {
          kind: "derived-branch",
          branch: "fix/checkout-flake",
          derived: "fix/checkout-flake-moved-3f9a",
        },
        { kind: "runtime-fallback", model: "claude-opus-5-5", fallback: "claude-sonnet-5-5" },
      ],
    });
    const headsUp = screen.getByTestId("session-move-headsup");
    expect(headsUp).toHaveTextContent("fix/checkout-flake-moved-3f9a");
    expect(headsUp).toHaveTextContent(
      "claude-opus-5-5 is not available on devbox. The session uses claude-sonnet-5-5."
    );
  });
});

describe("UT-066: ignored-files warning in the dialog", () => {
  const warning: SessionMoveNote = {
    kind: "ignored-deleted",
    count: 4,
    sizeLabel: "312 MB",
    partial: true,
  };

  it("Should warn with a lower-bound size on a managed worktree", () => {
    renderDialog({ notes: [warning, { kind: "ignored-not-copied" }] });
    expect(screen.getByTestId("session-move-headsup")).toHaveTextContent(
      "4 ignored items (at least 312 MB) in the worktree on MacBook are deleted when the worktree is removed."
    );
  });

  it("Should say before confirm that ignored files are not copied", () => {
    renderDialog({ notes: [warning, { kind: "ignored-not-copied" }] });
    expect(screen.getByTestId("session-move-notes")).toHaveTextContent(
      "Ignored files such as .env are not copied."
    );
  });

  it("Should keep the checkout note and no warning for a workspace-root session", () => {
    renderDialog({ notes: [{ kind: "checkout-keeps-changes" }, { kind: "ignored-not-copied" }] });
    const headsUp = screen.getByTestId("session-move-headsup");
    expect(headsUp).toHaveTextContent("Your checkout on MacBook keeps its current changes.");
    expect(headsUp).not.toHaveTextContent("are deleted when the worktree is removed");
  });
});

describe("UT-063: SessionMoveDivider", () => {
  it("Should read as one sentence naming both computers", () => {
    withUI(<SessionMoveDivider from={MOVE_MACBOOK} to={MOVE_DEVBOX_COMPUTER} />);
    const divider = screen.getByRole("group", { name: "Session moved from MacBook to devbox" });
    expect(divider).toHaveTextContent(/^Session moved·MacBookdevbox$/);
  });

  it("Should open only the side that is reachable", () => {
    const onOpen = vi.fn();
    withUI(
      <SessionMoveDivider
        from={MOVE_MACBOOK}
        onOpen={onOpen}
        reachable={{ from: true, to: false }}
        to={MOVE_DEVBOX_COMPUTER}
      />
    );
    const divider = screen.getByRole("group", { name: "Session moved from MacBook to devbox" });
    fireEvent.click(within(divider).getByRole("button", { name: "MacBook" }));
    expect(onOpen).toHaveBeenCalledExactlyOnceWith("from");
    expect(screen.queryByTestId("session-move-divider-to")).toBeNull();
  });
});

describe("UT-064: SessionMovedBanner", () => {
  const devbox = { ...MOVE_DEVBOX_COMPUTER, status: "connected" as const };

  function renderBanner(overrides: Partial<SessionMovedBannerProps> = {}) {
    const props = { onOpen: vi.fn(), onFork: vi.fn() };
    withUI(<SessionMovedBanner sourceName="MacBook" target={devbox} {...props} {...overrides} />);
    return props;
  }

  it("Should open the session on a reachable target", () => {
    const { onOpen } = renderBanner();
    const banner = screen.getByTestId("session-moved-banner");
    expect(banner).toHaveTextContent("This session moved to devbox.");
    fireEvent.click(within(banner).getByRole("button", { name: "Open on devbox" }));
    expect(onOpen).toHaveBeenCalledOnce();
  });

  it("Should say the target is offline and keep Fork", () => {
    renderBanner({ target: { ...devbox, status: "offline" } });
    const banner = screen.getByTestId("session-moved-banner");
    expect(banner).toHaveTextContent("devbox is offline.");
    expect(banner.textContent?.match(/offline/gi)).toHaveLength(1);
    expect(within(banner).getByRole("button", { name: "Open on devbox" })).toBeDisabled();
    expect(within(banner).getByRole("button", { name: "Fork" })).toBeEnabled();
  });

  it("Should drop Open on an unlinked target", () => {
    renderBanner({ target: { ...devbox, status: "unlinked" } });
    const banner = screen.getByTestId("session-moved-banner");
    expect(banner).toHaveTextContent("This session moved to devbox, which is no longer linked.");
    expect(within(banner).queryByRole("button", { name: /Open on/ })).toBeNull();
  });

  it("Should offer Remove worktree for a retained worktree", () => {
    const onRemove = vi.fn();
    renderBanner({ worktree: { reason: "changed_after_release_preview", onRemove } });
    const row = screen.getByTestId("session-moved-banner-worktree");
    expect(row).toHaveTextContent(
      "Worktree kept on MacBook: it changed after you reviewed it. It was not removed."
    );
    fireEvent.click(within(row).getByRole("button", { name: "Remove worktree" }));
    expect(onRemove).toHaveBeenCalledOnce();
  });

  it("Should wait for the target with Fork only while the move is committed", () => {
    renderBanner({ waiting: true });
    const banner = screen.getByTestId("session-moved-banner");
    expect(banner).toHaveTextContent(
      "This session is moving to devbox. Waiting for devbox to start it."
    );
    expect(within(banner).queryByRole("button", { name: /Open on/ })).toBeNull();
    expect(within(banner).getByRole("button", { name: "Fork" })).toBeEnabled();
  });
});

describe("UT-067: remove-worktree dialog", () => {
  function renderRelease(overrides: Partial<SessionReleaseCheckoutDialogViewProps> = {}) {
    const onConfirm = vi.fn();
    const props: SessionReleaseCheckoutDialogViewProps = {
      open: true,
      onOpenChange: vi.fn(),
      state: "differs",
      path: MOVE_RELEASE_PATH,
      sizeLabel: MOVE_RELEASE_SIZE,
      targetName: "devbox",
      differingFiles: MOVE_RELEASE_FILES,
      previewDigest: MOVE_RELEASE_DIGEST,
      pending: false,
      onConfirm,
      ...overrides,
    };
    const view = withUI(<SessionReleaseCheckoutDialogView {...props} />);
    return { onConfirm, props, view };
  }

  it("Should confirm with the digest of the preview on screen", () => {
    const { onConfirm } = renderRelease();
    fireEvent.click(screen.getByTestId("session-release-confirm"));
    expect(onConfirm).toHaveBeenCalledExactlyOnceWith(MOVE_RELEASE_DIGEST);
  });

  it("Should show the fresh list and the stale note, then confirm the fresh digest", async () => {
    const { onConfirm, props, view } = renderRelease();
    view.rerender(
      <UIProvider reducedMotion="never" skipAnimations>
        <SessionReleaseCheckoutDialogView
          {...props}
          differingFiles={MOVE_RELEASE_FILES_STALE}
          previewDigest={MOVE_RELEASE_DIGEST_STALE}
          state="stale"
        />
      </UIProvider>
    );
    expect(screen.getByTestId("session-release-stale")).toHaveTextContent(
      "The worktree changed. Review it again."
    );
    expect(screen.getByTestId("session-release-files")).toHaveTextContent("coupon-banner.tsx");
    const confirm = screen.getByTestId("session-release-confirm");
    expect(confirm).toBeDisabled();
    await waitFor(() => expect(confirm).toBeEnabled());
    fireEvent.click(confirm);
    expect(onConfirm).toHaveBeenCalledExactlyOnceWith(MOVE_RELEASE_DIGEST_STALE);
  });

  it("Should refuse a worktree another session uses", () => {
    renderRelease({ state: "in-use", inUseBy: "Fix coupon rounding" });
    expect(screen.getByTestId("session-release-confirm")).toBeDisabled();
    expect(screen.getByTestId("session-release-dialog")).toHaveTextContent(
      "Fix coupon rounding uses this worktree."
    );
  });
});

describe("UT-068: the card's computer list", () => {
  it("Should explain an unavailable computer in the expanded list without a pointer", () => {
    withUI(
      <SessionMoveTargetList
        onSelect={vi.fn()}
        selectedId={null}
        targets={[MOVE_TARGET_DEVBOX, MOVE_TARGET_OFFLINE]}
      />
    );
    fireEvent.click(screen.getByTestId("session-move-unavailable-toggle"));
    const row = screen.getByTestId(`session-move-target-${MOVE_TARGET_OFFLINE.computerId}`);
    expect(row).toHaveTextContent("workstation is offline. Last seen 3 hours ago.");
    expect(row).toHaveAttribute("aria-disabled", "true");
    expect(within(row).queryByRole("radio")).toBeNull();
  });

  it("Should select a computer through the radio group and filter a large fleet", async () => {
    const onSelect = vi.fn();
    withUI(
      <SessionMoveTargetList
        onSelect={onSelect}
        selectedId={MOVE_TARGET_DEVBOX.computerId}
        targets={MOVE_TARGETS_FLEET}
      />
    );
    const group = screen.getByRole("radiogroup", { name: "Computer" });
    expect(
      screen.getByTestId(`session-move-target-${MOVE_TARGET_DEVBOX.computerId}`)
    ).toHaveAttribute("aria-checked", "true");
    fireEvent.click(within(group).getByRole("radio", { name: MOVE_TARGET_STUDIO.name }));
    expect(onSelect).toHaveBeenCalledWith(MOVE_TARGET_STUDIO.computerId);

    fireEvent.change(screen.getByRole("searchbox", { name: "Filter computers" }), {
      target: { value: MOVE_TARGET_STUDIO.name },
    });
    await waitFor(() => expect(within(group).getAllByRole("radio")).toHaveLength(1));
  });
});

describe("Release and move block", () => {
  it.each([
    [1, "Mais 1 item ignorado será excluído junto com ela."],
    [3, "Mais 3 itens ignorados serão excluídos junto com ela."],
  ])("Should count %d ignored items in one Portuguese sentence", (ignoredCount, sentence) => {
    withUI(
      <LocaleProvider locale="pt-BR">
        <SessionMoveReleaseBlock
          branch="feat/login"
          files={[]}
          ignoredCount={ignoredCount}
          targetName="devbox"
        />
      </LocaleProvider>
    );

    expect(screen.getByText(sentence)).toBeInTheDocument();
  });
});

describe("UT-068: writers review and card receipts", () => {
  it("Should mark new writers and say when the list changed again", () => {
    withUI(<SessionMoveWritersReview notice="changed-again" writers={MOVE_WRITERS_CHANGED} />);
    const review = screen.getByTestId("session-move-writers-review");
    expect(review).toHaveTextContent("The running processes changed again. Review them again.");
    expect(review).toHaveTextContent("Nothing has stopped yet.");
    const rows = within(screen.getByTestId("session-move-writers")).getAllByRole("listitem");
    expect(rows[0]).not.toHaveTextContent("New");
    expect(rows[1]).toHaveTextContent("test watcher");
    expect(rows[1]).toHaveTextContent("New");
  });

  it.each<[SessionMoveRequestStatus, string]>([
    ["moved", "Moved to devbox"],
    ["failed", "Move to devbox failed: devbox didn't answer in time."],
    ["dismissed", "dismissed"],
    ["dismissed-by-message", "Dismissed: you sent a message"],
    ["expired", "expired"],
  ])("Should leave a %s receipt row", (status, text) => {
    withUI(
      <SessionMoveRequestCardView
        agentName="Claude"
        continuationPrompt="Run the full e2e suite."
        error="devbox didn't answer in time."
        movedTo="devbox"
        onConfirm={vi.fn()}
        onDismiss={vi.fn()}
        onSelect={vi.fn()}
        reason="The e2e suite needs the bigger box."
        selectedId={null}
        sourceName="MacBook"
        status={status}
        targets={[]}
      />
    );
    const receipt = screen.getByTestId("session-move-request-receipt");
    expect(receipt).toHaveAttribute("data-status", status);
    expect(receipt).toHaveTextContent(text);
  });
});

describe("UT-043: move of an always-on agent", () => {
  function renderMove(overrides: Partial<AgentMoveDialogViewProps> = {}) {
    const calls = {
      onSelect: vi.fn(),
      onMove: vi.fn(),
      onCheckAgain: vi.fn(),
      onCancelMove: vi.fn(),
      onOpenThere: vi.fn(),
      onOpenBlocker: vi.fn(),
      onClose: vi.fn(),
    };
    withUI(
      <AgentMoveDialogView
        agent={AGENT_MOVE_NAME}
        mainSessionId={AGENT_MOVE_MAIN}
        move={null}
        plan={AGENT_MOVE_PLAN}
        source={MOVE_MACBOOK}
        target={MOVE_TARGET_DEVBOX}
        targets={[MOVE_TARGET_DEVBOX, MOVE_TARGET_OFFLINE]}
        {...calls}
        {...overrides}
      />
    );
    return calls;
  }

  function renderRow(move: Parameters<typeof agentMoveRow>[0]) {
    const onAction = vi.fn();
    const row = agentMoveRow(move, AGENT_MOVE_NAME, "en");
    if (!row) throw new Error("This move holds no agent.");
    withUI(<AgentMoveRowView onAction={onAction} row={row} />);
    return { onAction, row, view: screen.getByTestId("agent-move-row") };
  }

  it("Should show the four groups of the plan and start the move", () => {
    const { onMove } = renderMove();
    const plan = screen.getByTestId("agent-move-plan");
    expect(within(plan).getByTestId("agent-move-clear")).toHaveTextContent(
      "Must finish firstNothing"
    );
    expect(plan).toHaveTextContent("Follow-ups (3) and timers (1)");
    expect(plan).toHaveTextContent("Used today: $1.20 of $5.00. It counts there too.");
    expect(plan).toHaveTextContent("SENTRY_TOKENSave it there");
    expect(plan).toHaveTextContent("GmailSign in there");
    expect(plan).toHaveTextContent("Browser sign-insCheck it there");
    expect(plan).toHaveTextContent(/Checks and schedules \(2\)Next check: \w+, Jan \d/);
    expect(plan).toHaveTextContent("Past conversations. You can still read them here.");
    fireEvent.click(screen.getByRole("button", { name: "Move to devbox" }));
    expect(onMove).toHaveBeenCalledOnce();
  });

  it("Should link each blocker to the place that ends it and only check again", () => {
    const { onCheckAgain, onMove, onOpenBlocker } = renderMove({ plan: AGENT_MOVE_BLOCKED });
    const blockers = screen.getByTestId("agent-move-blockers");
    const places = [
      ["Open approval", { kind: "session", sessionId: AGENT_MOVE_MAIN }],
      ["Open session", { kind: "session", sessionId: "sess-child" }],
      ["Open action", { kind: "session", sessionId: AGENT_MOVE_MAIN, panel: "companion" }],
      ["Open Loop", { kind: "loop", runId: "run-nightly" }],
      ["Open changes", { kind: "session", sessionId: "sess-child", panel: "review" }],
      ["Open schedules", { kind: "schedules" }],
    ] as const;
    for (const [name, place] of places) {
      fireEvent.click(within(blockers).getByRole("button", { name }));
      expect(onOpenBlocker).toHaveBeenLastCalledWith(place);
    }
    expect(blockers).toHaveTextContent("2 sessions of Assistant are open");
    expect(screen.queryByRole("button", { name: "Move to devbox" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Check again" }));
    expect(onCheckAgain).toHaveBeenCalledOnce();
    expect(onMove).not.toHaveBeenCalled();
  });

  it("Should explain each Git action and open the main session for a project without a worktree", () => {
    const { onOpenBlocker } = renderMove({
      plan: {
        ...AGENT_MOVE_BLOCKED,
        blockers: [
          { code: "uncommitted_work", count: 1, session_id: AGENT_MOVE_MAIN },
          { code: "unpushed_work", count: 2, session_id: AGENT_MOVE_MAIN },
        ],
      },
    });
    const blockers = screen.getByTestId("agent-move-blockers");
    expect(blockers).toHaveTextContent("Commit the changes in the project folder");
    expect(blockers).toHaveTextContent("Push the commits from the project folder");
    const links = within(blockers).getAllByRole("button", { name: "Open changes" });
    expect(links).toHaveLength(2);
    for (const link of links) {
      fireEvent.click(link);
      expect(onOpenBlocker).toHaveBeenLastCalledWith({
        kind: "session",
        sessionId: AGENT_MOVE_MAIN,
        panel: "review",
      });
    }
  });

  it("Should count equal work of one place in one row, and the same Loop once", () => {
    const loop = { code: "loop", count: 1, resource_id: "run-nightly" };
    renderMove({
      plan: {
        ...AGENT_MOVE_BLOCKED,
        blockers: [
          { code: "queued_message", count: 1, session_id: AGENT_MOVE_MAIN, resource_id: "q-1" },
          { code: "queued_message", count: 1, session_id: AGENT_MOVE_MAIN, resource_id: "q-2" },
          { ...loop, session_id: AGENT_MOVE_MAIN },
          loop,
        ],
        missing: [
          { code: "webhook_addresses", count: 1, resource_id: "hook-1" },
          { code: "webhook_addresses", count: 1, resource_id: "hook-2" },
        ],
      },
    });
    const blockers = screen.getByTestId("agent-move-blockers");
    expect(blockers).toHaveTextContent("2 messages wait in the queue");
    expect(blockers).toHaveTextContent("1 Loop is active");
    expect(within(blockers).getAllByRole("button", { name: /^Open/ })).toHaveLength(2);
    expect(screen.getByTestId("agent-move-plan")).toHaveTextContent("Webhook addresses (2)");
  });

  it("Should name the files of a different agent with the same name", () => {
    const { onOpenBlocker } = renderMove({ plan: AGENT_MOVE_DEFINITION });
    const conflict = screen.getByTestId("agent-move-definition");
    expect(conflict).toHaveTextContent("devbox has a different Assistant");
    expect(conflict).toHaveTextContent("AGENT.mdDifferent on the two computers");
    expect(conflict).toHaveTextContent("HEARTBEAT.mdOnly on MacBook");
    fireEvent.click(within(conflict).getByRole("button", { name: "Open instructions" }));
    expect(onOpenBlocker).toHaveBeenCalledExactlyOnceWith({ kind: "instructions" });
  });

  it("Should keep only the session links for an agent of another computer", () => {
    renderMove({ plan: AGENT_MOVE_BLOCKED, remote: true });
    const blockers = screen.getByTestId("agent-move-blockers");
    expect(within(blockers).getByRole("button", { name: "Open approval" })).toBeInTheDocument();
    expect(within(blockers).queryByRole("button", { name: "Open Loop" })).toBeNull();
    expect(within(blockers).queryByRole("button", { name: "Open schedules" })).toBeNull();
  });

  it("Should cancel a move only before its confirmation", () => {
    const { onCancelMove } = renderMove({ move: AGENT_MOVE_COPYING });
    expect(screen.getByTestId("agent-move-steps")).toHaveTextContent("Starting on devbox");
    fireEvent.click(screen.getByRole("button", { name: "Cancel move" }));
    expect(onCancelMove).toHaveBeenCalledOnce();
  });

  it("Should ask a computer that did not answer again, and not offer the cancel", () => {
    const { onMove } = renderMove({ move: AGENT_MOVE_NO_ANSWER });
    const dialog = screen.getByTestId("agent-move-dialog");
    expect(dialog).toHaveTextContent("devbox did not answer yet.");
    expect(within(dialog).queryByRole("button", { name: "Cancel move" })).toBeNull();
    fireEvent.click(within(dialog).getByRole("button", { name: "Try again" }));
    expect(onMove).toHaveBeenCalledOnce();
  });

  it("Should say why a move failed and that the agent works here again", () => {
    renderMove({ move: AGENT_MOVE_FAILED, lastStep: 1 });
    const dialog = screen.getByTestId("agent-move-dialog");
    expect(dialog).toHaveAttribute("data-stage", "failed");
    expect(dialog).toHaveTextContent("devbox did not answer in time.");
    expect(dialog).toHaveTextContent("Assistant is active here again");
  });

  it("Should return to the plan after a cancel", () => {
    renderMove({ move: AGENT_MOVE_CANCELED });
    expect(screen.getByTestId("agent-move-plan")).toBeInTheDocument();
    expect(agentMoveRow(AGENT_MOVE_CANCELED, AGENT_MOVE_NAME, "en")).toBeNull();
  });

  it("Should open the agent on the computer that it moved to", () => {
    const { onOpenThere } = renderMove({ move: AGENT_MOVE_DONE });
    const dialog = screen.getByTestId("agent-move-dialog");
    expect(dialog).toHaveTextContent("Assistant moved to devbox");
    expect(dialog).toHaveTextContent("Connect SENTRY_TOKEN and Gmail again there.");
    fireEvent.click(within(dialog).getByRole("button", { name: "Open there" }));
    expect(onOpenThere).toHaveBeenCalledOnce();
  });

  it.each([
    ["a move that runs", AGENT_MOVE_COPYING, "moving", "Show the move", "show"],
    ["no answer", AGENT_MOVE_NO_ANSWER, "no-answer", "Try again", "retry"],
    ["a moved agent", AGENT_MOVE_DONE, "moved", "Open there", "open"],
    ["a source without its target", AGENT_MOVE_LOST, "lost", "Restore here", "restore"],
    ["a first move without its source", AGENT_MOVE_PREPARED, "prepared", "Restore here", "restore"],
    ["an agent that moved again", AGENT_MOVE_ELSEWHERE, "elsewhere", "Open there", "open"],
  ] as const)("Should offer one action for %s", (_case, move, place, label, action) => {
    const { onAction, view } = renderRow(move);
    expect(view).toHaveAttribute("data-place", place);
    expect(within(view).getAllByRole("button")).toHaveLength(1);
    fireEvent.click(within(view).getByRole("button", { name: label }));
    expect(onAction).toHaveBeenCalledExactlyOnceWith(action);
  });

  it("Should give the copy no action while its source can still confirm", () => {
    const { row, view } = renderRow(agentMoveFixture({ role: "target", phase: "prepared" }));
    expect(row.place).toBe("arriving");
    expect(within(view).queryByRole("button")).toBeNull();
  });

  it("Should hold no agent after a restore gave it back to this computer", () => {
    const restored = { ...AGENT_MOVE_LOST, can_restore: false, owner_computer_id: "cmp_macbook" };
    expect(agentMoveRow(restored, AGENT_MOVE_NAME, "en")).toBeNull();
  });

  it("Should explain the stop in the panel only while nobody confirmed the other copy", () => {
    const noticeOf = (move: typeof AGENT_MOVE_DONE) => {
      const row = agentMoveRow(move, AGENT_MOVE_NAME, "en");
      return row && agentMoveNotice(row, AGENT_MOVE_NAME, "en");
    };
    expect(noticeOf(AGENT_MOVE_NO_ANSWER)).toMatchObject({
      badge: "Stopped",
      help: expect.stringContaining("Only one computer runs Assistant at a time."),
    });
    expect(noticeOf(AGENT_MOVE_DONE)).toMatchObject({ badge: "Moved", help: null });
  });

  it.each([
    ["source", AGENT_MOVE_LOST, "devbox", true],
    ["prepared target", AGENT_MOVE_PREPARED, "MacBook", false],
  ] as const)("Should confirm the restore on the %s", (_role, move, other, warnsAboutWork) => {
    const onRestore = vi.fn();
    withUI(
      <AgentMoveRestoreView
        agent={AGENT_MOVE_NAME}
        move={move}
        onClose={vi.fn()}
        onRestore={onRestore}
      />
    );
    const dialog = screen.getByTestId("agent-move-restore");
    expect(dialog).toHaveTextContent(`Use this only if ${other} will not return.`);
    expect(dialog.querySelector("time")).toHaveAttribute("datetime", move.copy_at);
    expect(dialog.textContent?.includes("Not in this copy")).toBe(warnsAboutWork);
    fireEvent.click(within(dialog).getByRole("button", { name: "Restore here" }));
    expect(onRestore).toHaveBeenCalledOnce();
  });

  it("Should name the present computer and refuse the restore when the agent moved again", () => {
    const onOpen = vi.fn();
    withUI(
      <AgentMoveElsewhereView
        agent={AGENT_MOVE_NAME}
        onClose={vi.fn()}
        onOpen={onOpen}
        place="studio"
      />
    );
    const dialog = screen.getByTestId("agent-move-reason");
    expect(dialog).toHaveTextContent("Assistant is on studio now");
    expect(within(dialog).queryByRole("button", { name: "Restore here" })).toBeNull();
    fireEvent.click(within(dialog).getByRole("button", { name: "Open there" }));
    expect(onOpen).toHaveBeenCalledOnce();
  });

  it("Should refuse the restore while another move is open", () => {
    withUI(<AgentMoveUnfinishedView agent={AGENT_MOVE_NAME} onClose={vi.fn()} />);
    const dialog = screen.getByTestId("agent-move-reason");
    expect(dialog).toHaveTextContent("Another move of Assistant is not finished");
    expect(within(dialog).getAllByRole("button")).toHaveLength(1);
  });

  it("Should say the move in Portuguese", () => {
    withUI(
      <LocaleProvider locale="pt-BR">
        <AgentMoveRowView
          onAction={vi.fn()}
          row={agentMoveRow(AGENT_MOVE_LOST, AGENT_MOVE_NAME, "pt-BR")!}
        />
      </LocaleProvider>
    );
    expect(screen.getByRole("button", { name: "Restaurar aqui" })).toBeInTheDocument();
  });
});

describe("UT-043: Open there through the calls of the move", () => {
  type Reply = { status?: number; body: unknown };
  type Target = { agent: ReturnType<typeof agentInstanceFixture>; calls: string[] };
  type Routes = Record<"read" | "resume" | "ensure-main", (computer: Target) => Reply>;
  const PAUSED = agentInstanceFixture({
    id: AGENT_MOVE_DONE.instance_id,
    agent_name: "assistant",
    label: AGENT_MOVE_NAME,
    state: "paused",
    pause_reason: "manual",
    main_session_id: "",
  });
  const MAIN = "sess-main-there";
  /** The dialog loads on demand, and a loaded runner can be slow to give it. */
  const CHUNK = { timeout: 10_000 };

  afterEach(() => {
    closeAgentMoveDialog();
    mockNavigate.mockReset();
    vi.restoreAllMocks();
  });

  const reply = (status: number, code: string): Reply => ({
    status,
    body: { code, error: "The raw text of the daemon." },
  });

  /** The agent of the destination, behind its real routes. A test changes what one route answers. */
  function renderOpenThere({
    there = PAUSED,
    owner = { id: MOVE_DEVBOX_COMPUTER.id, name: MOVE_DEVBOX_COMPUTER.name },
    scopes = ["sessions:operate", "settings:write"],
    routes = {},
  }: {
    there?: typeof PAUSED;
    owner?: { id: string; name: string };
    scopes?: string[];
    routes?: Partial<Routes>;
  } = {}) {
    const computer: Target = { agent: there, calls: [] };
    const answers: Routes = {
      read: () => ({ body: { instance: computer.agent } }),
      resume: () => {
        computer.agent = { ...computer.agent, state: "active", pause_reason: "" };
        return { body: { instance: computer.agent } };
      },
      "ensure-main": () => {
        computer.agent = { ...computer.agent, main_session_id: MAIN };
        return { body: { instance: computer.agent } };
      },
      ...routes,
    };
    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = new URL(input instanceof Request ? input.url : String(input));
      const prefix = owner.id === DEFAULT_REMOTE_STATUS.computer_id ? "" : `/c/${owner.id}`;
      const agentPath = `${prefix}/api/agent-instances/${there.id}`;
      const respond = ({ status = 200, body }: Reply) => Response.json(body, { status });
      if (url.pathname === agentPath) {
        computer.calls.push("read");
        return respond(answers.read(computer));
      }
      for (const route of ["resume", "ensure-main"] as const) {
        if (url.pathname !== `${agentPath}/${route}`) continue;
        expect(url.searchParams.get("profile")).toBe(there.profile_name);
        computer.calls.push(route);
        return respond(answers[route](computer));
      }
      const sessionPath = `${prefix}/api/sessions/`;
      if (url.pathname.startsWith(sessionPath)) {
        const id = url.pathname.slice(sessionPath.length);
        return respond({ body: { session: { ...primarySessionFixture, id } } });
      }
      return respond({ status: 404, body: { code: "not_found", error: "Not in this test." } });
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const [devbox] = DEFAULT_COMPUTERS_LIST.computers;
    client.setQueryData(computersListOptions().queryKey, {
      ...DEFAULT_COMPUTERS_LIST,
      computers: [{ ...devbox!, id: MOVE_DEVBOX_COMPUTER.id, name: "devbox", scopes }] as never,
    });
    client.setQueryData(remoteStatusOptions().queryKey, DEFAULT_REMOTE_STATUS);
    const move = {
      ...AGENT_MOVE_DONE,
      target: { ...AGENT_MOVE_DONE.target, computer_id: owner.id, computer_name: owner.name },
      owner_computer_id: owner.id,
      owner_computer_name: owner.name,
    };
    const state = {
      instance: { ...PAUSED, pause_reason: "moving" as const, main_session_id: AGENT_MOVE_MAIN },
      held: true,
      move,
      row: agentMoveRow(move, AGENT_MOVE_NAME, "en"),
      notice: null,
    };
    const openInThisWindow = vi.fn();
    withUI(
      <QueryClientProvider client={client}>
        <AgentMoveRow computerId="local" openInThisWindow={openInThisWindow} state={state} />
        <AgentMoveHost
          computerId="local"
          focused
          openInThisWindow={openInThisWindow}
          openSession={vi.fn()}
          state={state}
        />
      </QueryClientProvider>
    );
    fireEvent.click(screen.getByRole("button", { name: "Open there" }));
    return { computer, openInThisWindow };
  }

  const count = (calls: readonly string[], route: string) =>
    calls.filter(call => call === route).length;

  it("Should resume a paused agent without a conversation only after the person asks", async () => {
    let starting = true;
    const { computer, openInThisWindow } = renderOpenThere({
      routes: {
        "ensure-main": target => {
          if (!starting) throw new Error("The main session starts one time.");
          starting = false;
          target.agent = { ...target.agent, main_session_id: MAIN };
          return reply(409, "agent_instance_starting");
        },
      },
    });
    const dialog = await screen.findByTestId("agent-paused-there", undefined, CHUNK);
    expect(dialog).toHaveTextContent("Assistant is paused on devbox");
    expect(computer.calls).toEqual(["read"]);
    expect(openInThisWindow).not.toHaveBeenCalled();

    const button = within(dialog).getByRole("button", { name: "Resume and open" });
    fireEvent.click(button);
    await waitFor(() => expect(computer.calls).toContain("ensure-main"));
    // The other computer still starts the session, so the dialog waits for its ID.
    expect(button).toBeDisabled();
    await waitFor(
      () =>
        expect(openInThisWindow).toHaveBeenCalledExactlyOnceWith(
          expect.objectContaining({ id: MAIN, computerId: MOVE_DEVBOX_COMPUTER.id })
        ),
      { timeout: 4_000 }
    );
    expect(count(computer.calls, "resume")).toBe(1);
    await waitFor(() => expect(screen.queryByTestId("agent-paused-there")).toBeNull());
  });

  it("Should not resume the agent again when the answer of the resume was lost", async () => {
    const { computer, openInThisWindow } = renderOpenThere({
      routes: {
        resume: target => {
          target.agent = { ...target.agent, state: "active", pause_reason: "" };
          return reply(503, "computer_response_timeout");
        },
      },
    });
    const dialog = await screen.findByTestId("agent-paused-there", undefined, CHUNK);
    fireEvent.click(within(dialog).getByRole("button", { name: "Resume and open" }));
    const again = await within(dialog).findByRole("button", { name: "Try again" });
    expect(dialog).toHaveTextContent("Could not open Assistant on devbox.");
    expect(dialog).toHaveTextContent("devbox did not answer in time.");
    expect(dialog).not.toHaveTextContent("is paused");

    fireEvent.click(again);
    await waitFor(() =>
      expect(openInThisWindow).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ id: MAIN })
      )
    );
    expect(count(computer.calls, "resume")).toBe(1);
  });

  it("Should give no action without the permission to change the other computer", async () => {
    const { computer } = renderOpenThere({ scopes: ["sessions:operate"] });
    const dialog = await screen.findByTestId("agent-move-reason", undefined, CHUNK);
    expect(dialog).toHaveTextContent("Assistant is paused on devbox");
    expect(within(dialog).getAllByRole("button")).toHaveLength(1);
    fireEvent.click(within(dialog).getByRole("button", { name: "Close" }));
    await waitFor(() => expect(screen.queryByTestId("agent-move-reason")).toBeNull());
    expect(computer.calls).toEqual(["read"]);
  });

  it("Should open the conversation of a paused agent and keep the pause", async () => {
    const { computer, openInThisWindow } = renderOpenThere({
      there: { ...PAUSED, main_session_id: MAIN },
    });
    await waitFor(() =>
      expect(openInThisWindow).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ id: MAIN })
      )
    );
    expect(computer.calls).toEqual(["read"]);
    expect(screen.queryByTestId("agent-paused-there")).toBeNull();
  });

  it("Should open the page of a paused agent that came to this computer", async () => {
    const { computer, openInThisWindow } = renderOpenThere({
      owner: { id: DEFAULT_REMOTE_STATUS.computer_id!, name: "MacBook Pro" },
    });
    await waitFor(() =>
      expect(mockNavigate).toHaveBeenCalledExactlyOnceWith({
        to: "/agents/$name",
        params: { name: "assistant" },
        search: { workspace: PAUSED.workspace_id, profile: PAUSED.profile_name },
      })
    );
    expect(openInThisWindow).not.toHaveBeenCalled();
    expect(computer.calls).toEqual(["read"]);
  });

  it("Should say that the other computer is offline, and not that the agent is paused", async () => {
    const error = vi.spyOn(toast, "error");
    renderOpenThere({ routes: { read: () => reply(503, "computer_offline") } });
    await waitFor(() =>
      expect(error).toHaveBeenCalledExactlyOnceWith("Could not open Assistant on devbox.", {
        description: "devbox is offline.",
      })
    );
    expect(screen.queryByTestId("agent-paused-there")).toBeNull();
  });
});
