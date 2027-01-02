// Suite: attention notifier activation target
// Invariant: an agent notification keeps its session and workspace identity
// even before the attention catalog resolves the sending session, and every notification jump
// asks to reuse an existing Session window instead of opening a tab per session (#1927).
// A layout upgrade is offered to the toast once per occurrence per client, across reloads.
// A terminal request is told once, when it arrives after the first list and its session is known.
// A handled session or terminal request withdraws its system notification, which outlives the toast.
// Owning layer: OS notifier. No prior suite owned this delivery-to-jump mapping.
import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { toast } from "@compozy/ui";

import { DELIVERY_BATCH_MS, type AttentionDelivery } from "../../lib/attention-delivery";
import { publishAttentionEdge } from "../../lib/attention-edge-bus";
import type {
  OsAttentionRow,
  OsLayoutUpgradeAttentionRow,
  OsSessionAttentionRow,
  OsTerminalInputAttentionRow,
} from "../../lib/attention-model";
import type { PresentAttentionToast } from "../../lib/attention-toast-request";
import {
  takeUntoldLayoutUpgrades,
  TOLD_LAYOUT_UPGRADES_CAP,
} from "../../lib/layout-upgrade-toasts";
import { showSystemNotification } from "../../lib/system-notification-channel";
import {
  attentionJumpTargetFor,
  attentionSettingsRouteFor,
  useAttentionNotifier,
  type UseAttentionNotifierOptions,
} from "../use-attention-notifier";
import { useLayoutUpgradeToast, type LayoutUpgradeToastOptions } from "../use-layout-upgrade-toast";
import {
  useTerminalInputNotices,
  type TerminalInputNoticesOptions,
} from "../use-terminal-input-notices";

// The app is in the background, where only system notifications are on.
vi.mock("@/hooks/use-document-active", () => ({ useDocumentActive: () => false }));
vi.mock("@/systems/agent/hooks/use-agent-identity-view", async importOriginal => ({
  ...(await importOriginal<object>()),
  useAgentIdentityResolverView: () => (name: string) => ({ label: name }),
}));
vi.mock("../use-attention-policy", () => ({
  useAttentionPolicy: () => ({
    toasts: false,
    sound: false,
    system: true,
    mutedWorkspaceIds: new Set<string>(),
  }),
}));
vi.mock("../use-attention-jump", () => ({ useAttentionJump: () => vi.fn() }));
vi.mock("../use-terminal-input-jump", () => ({ useTerminalInputJump: () => vi.fn() }));
vi.mock("../use-os-shell", () => ({ useOsShell: () => ({ coordinator: {} }) }));

/** The notifications this platform put on screen. */
function stubSystemNotifications() {
  const shown: { close: () => void }[] = [];
  class StubNotification {
    static permission = "granted";
    onclick: (() => void) | null = null;
    onclose: (() => void) | null = null;
    close = vi.fn();
    constructor() {
      shown.push(this);
    }
  }
  vi.stubGlobal("Notification", StubNotification);
  onTestFinished(() => {
    vi.unstubAllGlobals();
  });
  return shown;
}

function needsYouDelivery(id: string) {
  return {
    kind: "needs-you" as const,
    key: `needs-you:${id}`,
    target: {
      id,
      title: id,
      agentName: "claude",
      workspaceId: "ws-alpha",
      workspaceLabel: "alpha",
      badge: "waiting-for-input" as const,
      reason: "Question pending",
    },
  };
}

describe("attentionJumpTargetFor", () => {
  it("Should preserve an unresolved agent notification's session identity", () => {
    expect(
      attentionJumpTargetFor({
        kind: "agent",
        key: "agent:ntf-1",
        notification: {
          profile_id: "00000000000000000000000000",
          profile_name: "default",
          notification_id: "ntf-1",
          session_id: "sess-alpha",
          workspace_id: "ws-alpha",
          title: "Review ready",
          body: "",
          at: "2026-07-13T12:05:00Z",
        },
        target: null,
      })
    ).toEqual({ sessionId: "sess-alpha", workspaceId: "ws-alpha", reuseSessionWindow: true });
  });

  it("Should jump from a needs-you notification reusing a Session window", () => {
    expect(attentionJumpTargetFor(needsYouDelivery("sess-beta"))).toEqual({
      sessionId: "sess-beta",
      agentName: "claude",
      workspaceId: "ws-alpha",
      reuseSessionWindow: true,
    });
  });

  it("Should jump from a child's request to its parent and leave the agent to the jump", () => {
    const delivery = { ...needsYouDelivery("sess-child"), parentSessionId: "sess-parent" };
    expect(attentionJumpTargetFor(delivery)).toEqual({
      sessionId: "sess-parent",
      workspaceId: "ws-alpha",
      reuseSessionWindow: true,
    });
  });
});

describe("attentionSettingsRouteFor", () => {
  const notification = {
    profile_id: "00000000000000000000000000",
    profile_name: "default",
    notification_id: "onot-1",
    session_id: "",
    workspace_id: "",
    title: "Restart report",
    body: "Needs you: 1.",
    at: "2027-01-01T15:04:00Z",
  };

  it("Should open the report from a restart notice, and nothing from another notice", () => {
    const delivery = (action: string, resource: string) => ({
      kind: "agent" as const,
      key: "agent:onot-1",
      notification: { ...notification, action, resource },
      target: null,
    });

    expect(attentionSettingsRouteFor(delivery("restart_report", "rst-9f2c10"))).toEqual({
      pathname: "/settings/general",
      search: { restart: "rst-9f2c10", notice: "onot-1" },
    });
    expect(attentionSettingsRouteFor(delivery("restart_report", "weather"))).toBeNull();
    expect(attentionSettingsRouteFor(needsYouDelivery("sess-beta"))).toBeNull();
  });
});

function layoutUpgrade(
  occurrence: string,
  overrides: Partial<OsLayoutUpgradeAttentionRow> = {}
): OsLayoutUpgradeAttentionRow {
  return {
    kind: "layout-upgrade",
    id: "ws-atlas",
    notificationId: occurrence,
    title: "Your windows are now tabs",
    workspaceId: "ws-atlas",
    workspaceLabel: "atlas",
    reason: "4 windows became 2 tabs.",
    occurredAt: "2026-11-13T09:00:00Z",
    stale: false,
    ...overrides,
  };
}

describe("takeUntoldLayoutUpgrades", () => {
  beforeEach(() => localStorage.clear());

  it("Should offer each occurrence once, also to a fresh page after a reload", () => {
    const first = layoutUpgrade("occ-1");
    const loopNode: OsAttentionRow = {
      kind: "loop-node",
      id: "node-1",
      title: "Loop step",
      state: "waiting",
    };

    expect(takeUntoldLayoutUpgrades([loopNode, first], new Set())).toEqual([first]);
    expect(takeUntoldLayoutUpgrades([first], new Set())).toEqual([]);

    const second = layoutUpgrade("occ-2");
    expect(takeUntoldLayoutUpgrades([first, second], new Set())).toEqual([second]);
  });

  it("Should not count a row from a stale list as told", () => {
    const row = layoutUpgrade("occ-1");

    expect(takeUntoldLayoutUpgrades([{ ...row, stale: true }], new Set())).toEqual([]);
    expect(takeUntoldLayoutUpgrades([row], new Set())).toEqual([row]);
  });

  it("Should not toast again an occurrence that left the list and is listed again", () => {
    const listed = Array.from({ length: 70 }, (_, index) => layoutUpgrade(`occ-${index}`));
    expect(takeUntoldLayoutUpgrades(listed, new Set())).toHaveLength(70);

    // A reload with more unread upgrade items than the bell shows at once: none toasts again.
    expect(takeUntoldLayoutUpgrades(listed, new Set())).toEqual([]);

    // A list without the first occurrence records a new one; the first then comes back.
    const next = layoutUpgrade("occ-70");
    expect(takeUntoldLayoutUpgrades([...listed.slice(1), next], new Set())).toEqual([next]);
    expect(takeUntoldLayoutUpgrades([...listed, next], new Set())).toEqual([]);
  });

  it("Should bound the record by dropping unlisted occurrences before listed ones", () => {
    const old = Array.from({ length: TOLD_LAYOUT_UPGRADES_CAP }, (_, index) =>
      layoutUpgrade(`old-${index}`)
    );
    takeUntoldLayoutUpgrades(old, new Set());
    const listed = [old[0]!, layoutUpgrade("new-1")];

    expect(takeUntoldLayoutUpgrades(listed, new Set())).toEqual([listed[1]]);
    const stored: string[] = JSON.parse(localStorage.getItem("compozy.layout-upgrade.toasted")!);
    expect(stored).toHaveLength(TOLD_LAYOUT_UPGRADES_CAP);
    expect(stored).toContain("old-0");
    expect(stored).toContain("new-1");
    expect(stored).not.toContain("old-1");
  });

  it("Should read storage only for an occurrence the page has not seen", () => {
    const told = new Set<string>();
    const row = layoutUpgrade("occ-1");
    expect(takeUntoldLayoutUpgrades([row], told)).toEqual([row]);
    const read = vi.spyOn(Storage.prototype, "getItem");

    // The notifier re-renders with the same list.
    expect(takeUntoldLayoutUpgrades([row], told)).toEqual([]);
    expect(read).not.toHaveBeenCalled();

    const next = layoutUpgrade("occ-2");
    expect(takeUntoldLayoutUpgrades([row, next], told)).toEqual([next]);
    expect(read).toHaveBeenCalledOnce();
    read.mockRestore();
  });

  it("Should keep telling once per page when storage is unreadable", () => {
    localStorage.setItem("compozy.layout-upgrade.toasted", "{not json");
    const told = new Set<string>();
    const row = layoutUpgrade("occ-1");

    expect(takeUntoldLayoutUpgrades([row], told)).toEqual([row]);
    expect(takeUntoldLayoutUpgrades([row], told)).toEqual([]);
  });
});

// Invariant: an occurrence suppressed by an open bell, a muted workspace or toasts turned off counts
// as told and never toasts later; occurrences that arrive together share one toast.
describe("useLayoutUpgradeToast", () => {
  beforeEach(() => {
    localStorage.clear();
    vi.restoreAllMocks();
  });

  function render(
    finished: OsLayoutUpgradeAttentionRow[],
    options: Partial<Omit<LayoutUpgradeToastOptions, "sections">> = {}
  ) {
    const present = vi.fn<PresentAttentionToast>();
    const initial: LayoutUpgradeToastOptions = {
      sections: { needsYou: [], finished },
      bellOpen: false,
      toasts: true,
      mutedWorkspaceIds: new Set(),
      onOpenBell: () => undefined,
      presentToast: present,
      ...options,
    };
    const hook = renderHook((props: LayoutUpgradeToastOptions) => useLayoutUpgradeToast(props), {
      initialProps: initial,
    });
    return { present, hook, initial };
  }

  it.each([
    ["the bell is open", { bellOpen: true }],
    ["toasts are off", { toasts: false }],
    ["the workspace is muted", { mutedWorkspaceIds: new Set(["ws-atlas"]) }],
  ])("Should count an occurrence as told without a toast when %s", (_, suppression) => {
    const row = layoutUpgrade("occ-1");
    const { present, hook, initial } = render([row], suppression);
    expect(present).not.toHaveBeenCalled();

    hook.rerender({
      ...initial,
      bellOpen: false,
      toasts: true,
      mutedWorkspaceIds: new Set(),
      sections: { needsYou: [], finished: [{ ...row }] },
    });
    expect(present).not.toHaveBeenCalled();
  });

  it("Should raise one toast for occurrences that arrive together, skipping muted ones", () => {
    const rows = [
      layoutUpgrade("occ-1"),
      layoutUpgrade("occ-2", { id: "ws-beta", workspaceId: "ws-beta", workspaceLabel: "beta" }),
      layoutUpgrade("occ-3", { id: "ws-gamma", workspaceId: "ws-gamma", workspaceLabel: "gamma" }),
    ];
    const { present } = render(rows, { mutedWorkspaceIds: new Set(["ws-gamma"]) });

    expect(present).toHaveBeenCalledOnce();
    expect(present.mock.calls[0]?.[0]).toMatchObject({
      kind: "layout-upgrade",
      id: "layout-upgrade:occ-1,occ-2",
      body: "Floating and minimized windows are tabs now.",
      meta: "atlas · beta",
    });
  });
});

function terminalInput(
  id: string,
  overrides: Partial<OsTerminalInputAttentionRow> = {}
): OsTerminalInputAttentionRow {
  return {
    kind: "terminal-input",
    id,
    sessionId: "sess-atlas",
    title: "Atlas migration",
    agentName: "claude",
    terminalId: "term-1",
    workspaceId: "ws-atlas",
    workspaceLabel: "atlas",
    reason: "Password requested: [sudo] password for pedro:",
    requestedAt: "2026-11-13T09:00:00Z",
    redacted: true,
    stale: false,
    ...overrides,
  };
}

describe("useTerminalInputNotices", () => {
  function render(
    rows: OsTerminalInputAttentionRow[],
    context: { focused?: string; terminal?: string } = {}
  ) {
    const deliver = vi.fn<(batch: AttentionDelivery[]) => void>();
    const options = (needsYou: OsAttentionRow[]): TerminalInputNoticesOptions => ({
      sections: { needsYou, finished: [] },
      current: true,
      complete: true,
      context: {
        mutedWorkspaceIds: new Set(["ws-muted"]),
        focusedSessionId: context.focused ?? null,
        focusedTerminalId: context.terminal ?? null,
        appActive: true,
        resolve: () => null,
      },
      deliver,
    });
    const hook = renderHook(
      (props: TerminalInputNoticesOptions) => useTerminalInputNotices(props),
      {
        initialProps: options(rows),
      }
    );
    return { deliver, list: (next: OsAttentionRow[]) => hook.rerender(options(next)) };
  }

  it("Should tell a request once, and not one that was open at the start", () => {
    const open = terminalInput("req-open");
    const { deliver, list } = render([open]);
    expect(deliver).not.toHaveBeenCalled();

    const fresh = terminalInput("req-new");
    list([open, fresh]);
    list([open, { ...fresh }]);
    expect(deliver).toHaveBeenCalledExactlyOnceWith([
      { kind: "terminal-input", key: "terminal-input:req-new", row: fresh },
    ]);
  });

  it("Should wait for the session so that the notice can name it", () => {
    const { deliver, list } = render([]);

    list([terminalInput("req-1", { ownerPending: true, title: "Password requested" })]);
    expect(deliver).not.toHaveBeenCalled();

    list([terminalInput("req-1")]);
    expect(deliver.mock.calls[0]?.[0]).toMatchObject([{ row: { title: "Atlas migration" } }]);
  });

  it("Should not tell a request of a muted project or of the session on screen", () => {
    const { deliver, list } = render([], { focused: "sess-atlas" });

    list([
      terminalInput("req-seen"),
      terminalInput("req-muted", { sessionId: "sess-other", workspaceId: "ws-muted" }),
    ]);

    expect(deliver).not.toHaveBeenCalled();
  });

  it("Should not tell a request of the terminal on screen", () => {
    const { deliver, list } = render([], { terminal: "term-1" });
    const other = terminalInput("req-other", { terminalId: "term-2" });

    list([terminalInput("req-seen"), other]);

    expect(deliver).toHaveBeenCalledExactlyOnceWith([
      { kind: "terminal-input", key: "terminal-input:req-other", row: other },
    ]);
  });

  it("Should take the toast away when the request ends", () => {
    const active = vi
      .spyOn(toast, "activeIds")
      .mockReturnValue(["terminal-input:req-1", "needs-you:sess-atlas"]);
    const dismiss = vi.spyOn(toast, "dismiss").mockImplementation(() => undefined);
    const { list } = render([terminalInput("req-1")]);
    expect(dismiss).not.toHaveBeenCalled();

    list([]);

    expect(dismiss).toHaveBeenCalledExactlyOnceWith("terminal-input:req-1");
    active.mockRestore();
    dismiss.mockRestore();
  });

  it("Should withdraw the system notification when the request ends", () => {
    const shown = stubSystemNotifications();
    const { list } = render([terminalInput("req-system")]);
    showSystemNotification({ title: "Atlas migration", tag: "terminal-input:req-system" });
    expect(shown[0]?.close).not.toHaveBeenCalled();

    list([]);

    expect(shown[0]?.close).toHaveBeenCalledOnce();
  });
});

describe("useAttentionNotifier in the background", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  function waitingSession(id: string): OsSessionAttentionRow {
    return {
      kind: "session",
      id,
      title: "Atlas migration",
      agentName: "claude",
      workspaceId: "ws-atlas",
      workspaceLabel: "atlas",
      badge: "waiting-for-input",
      reason: "Question pending",
      changedAt: "2026-11-13T09:00:00Z",
      muted: false,
      stale: false,
    };
  }

  function edge(id: string, to: "waiting-for-input" | "running") {
    return {
      profile_id: "00000000000000000000000000",
      profile_name: "default",
      session_id: id,
      workspace_id: "ws-atlas",
      from: to === "running" ? ("waiting-for-input" as const) : ("running" as const),
      to,
      class: to === "running" ? ("none" as const) : ("needs-you" as const),
      at: "2026-11-13T09:00:00Z",
    };
  }

  /** Renders the notifier and waits for the system notification of a session that asks. */
  function ask(id: string) {
    const shown = stubSystemNotifications();
    const options = (needsYou: OsAttentionRow[]): UseAttentionNotifierOptions => ({
      sections: { needsYou, finished: [] },
      sectionsComplete: true,
      sectionsCurrent: true,
      streamLive: true,
      focusedSessionId: null,
      onOpenBell: () => undefined,
      bellOpen: false,
      presentToast: () => undefined,
    });
    const hook = renderHook((props: UseAttentionNotifierOptions) => useAttentionNotifier(props), {
      initialProps: options([waitingSession(id)]),
    });
    onTestFinished(() => hook.unmount());
    act(() => {
      publishAttentionEdge(edge(id, "waiting-for-input"));
      vi.advanceTimersByTime(DELIVERY_BATCH_MS);
    });
    expect(shown).toHaveLength(1);
    return { shown, list: (needsYou: OsAttentionRow[]) => hook.rerender(options(needsYou)) };
  }

  it("Should keep the system notification until the session no longer needs the operator", () => {
    const { shown, list } = ask("sess-listed");
    list([waitingSession("sess-listed")]);
    expect(shown[0]?.close).not.toHaveBeenCalled();

    list([]);

    expect(shown[0]?.close).toHaveBeenCalledOnce();
  });

  it("Should withdraw the system notification at once when the session resumes", () => {
    const { shown } = ask("sess-resumed");

    act(() => publishAttentionEdge(edge("sess-resumed", "running")));

    expect(shown[0]?.close).toHaveBeenCalledOnce();
  });
});
