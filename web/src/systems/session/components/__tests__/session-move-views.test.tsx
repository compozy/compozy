// Suite: Continue on another computer — pure views.
// Invariant: each move surface renders the state its props describe and hands back exactly what
// the operator reviewed: an unselectable row never submits, the divider names both computers, the
// moved banner keeps only actions that can work, the card's list selects through its radio group,
// the release dialog confirms the digest on screen and re-arms after a stale refresh, and the
// writers review marks what is new.
// Owning layer: the pure views in `components/session-move-*`; data wiring is out of scope.
// Canonical suite: this file. Read models live in lib/__tests__/session-move.test.ts.
import { LocaleProvider } from "@compozy/i18n/react";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";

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
import type { SessionMoveNote, SessionMoveRequestStatus } from "../../lib/session-move-view";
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
