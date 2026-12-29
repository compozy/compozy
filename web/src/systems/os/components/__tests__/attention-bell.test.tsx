// Suite: OS attention bell rows
// Invariant: the bell renders Needs you and Finished as separate, populated-only
// sections; finished-unseen work can be acknowledged independently of opening it; muted
// and stale rows stay listed and activatable; loop-node rows render only when
// supplied and hand their deep-link state to the host; scripts waiting for approval group above
// Needs you, approve or open Heartbeat without acknowledging anything, and keep the bell from
// reading as all quiet. A layout-upgrade row is news with nowhere to open: it lists under
// Finished (visible, never counted), and activating it marks it read and leaves the bell where
// it is. A device that waits for its confirmation is decided in place, above the scripts.
// Boundary IN: AttentionBell props, section shape, and row union.
// Boundary OUT: menubar navigation and the cross-workspace jump.
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { LocaleProvider } from "@compozy/i18n/react";
import { Popover } from "@compozy/ui";

import { ScriptApprovalsBellSection, type ScriptApprovalItem } from "@/systems/agent";
import { DeviceConfirmationsBellSection } from "@/systems/credentials";
import { pendingApproverFixture } from "@/systems/credentials/mocks/fixtures";

import type {
  OsAttentionSections,
  OsLayoutUpgradeAttentionRow,
  OsLoopNodeAttentionRow,
  OsLoopRequestAttentionRow,
  OsRetiredHookAttentionRow,
  OsSessionAttentionRow,
  OsTerminalInputAttentionRow,
} from "../../lib/attention-model";
import { AttentionBell } from "../attention-bell";

const WAITING: OsLoopNodeAttentionRow = {
  kind: "loop-node",
  id: "waiting",
  title: "Loop nodes waiting on you",
  state: "waiting",
};

const ATTENTION: OsLoopNodeAttentionRow = {
  kind: "loop-node",
  id: "attention",
  title: "Loop nodes needing attention",
  state: "attention",
};

const TERMINAL_INPUT: OsTerminalInputAttentionRow = {
  kind: "terminal-input",
  id: "req-3f8a",
  title: "Password requested",
  agentName: "claude-code",
  terminalId: "term-9cd7e14b2a66",
  workspaceId: "ws-atlas",
  workspaceLabel: "atlas",
  reason: "I need the staging database password",
  requestedAt: "2026-08-25T12:44:00Z",
  redacted: true,
  stale: false,
};

const LOOP_REQUEST: OsLoopRequestAttentionRow = {
  kind: "loop-request",
  id: "ws-release:run-1:publish:0",
  title: "publish",
  workspaceId: "ws-release",
  workspaceLabel: "release",
  runId: "run-1",
  loopName: "release-train",
  nodeId: "publish",
  itemIndex: 0,
  requestKind: "review",
  openedAt: "2026-07-20T12:00:00Z",
  expiresAt: "2026-07-20T12:04:00Z",
  stale: false,
};

const LAYOUT_UPGRADE: OsLayoutUpgradeAttentionRow = {
  kind: "layout-upgrade",
  id: "ws-atlas",
  notificationId: "layout-upgrade:ws-atlas:default:2026-11-13T09:00:00Z",
  title: "Your windows are now tabs",
  workspaceId: "ws-atlas",
  workspaceLabel: "atlas",
  reason: "4 windows became 2 tabs.",
  occurredAt: "2026-11-13T09:00:00Z",
  stale: false,
};

const RETIRED_SAFETY_HOOK: OsRetiredHookAttentionRow = {
  kind: "retired-hook",
  id: "retired_task_pre_claim_hook",
  notificationId: "retired-hook:retired_task_pre_claim_hook:2026-11-13T09:00:00Z",
  title: "Safety hook retired: task.run.pre_claim",
  workspaceId: "",
  workspaceLabel: "User",
  reason:
    "1 retired task.run.pre_claim safety hook no longer runs. Migrate to loop.execution.pre_claim.",
  occurredAt: "2026-11-13T09:00:00Z",
  stale: false,
};

function sessionRow(overrides: Partial<OsSessionAttentionRow> = {}): OsSessionAttentionRow {
  return {
    kind: "session",
    id: "sess-1",
    title: "Refactor session store",
    agentName: "claude",
    workspaceId: "ws-compozy",
    workspaceLabel: "compozy",
    badge: "waiting-for-input",
    reason: "Should I drop the legacy column?",
    changedAt: "2026-07-20T12:00:00Z",
    muted: false,
    stale: false,
    ...overrides,
  };
}

function renderBell(sections: Partial<OsAttentionSections> = {}, onSelect = vi.fn()) {
  render(
    <Popover open>
      <AttentionBell
        loading={false}
        onSelect={onSelect}
        sections={{ needsYou: [], finished: [], ...sections }}
        sessionsDisconnected={false}
      />
    </Popover>
  );
  return onSelect;
}

describe("AttentionBell sections", () => {
  it("Should let the operator reach earlier requests without clearing the current page", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    const onAcknowledge = vi.fn();
    render(
      <Popover open>
        <AttentionBell
          loading={false}
          page={{ number: 1, canAdvance: true, onChange }}
          onSelect={vi.fn()}
          onAcknowledge={onAcknowledge}
          sections={{ needsYou: [sessionRow()], finished: [] }}
          sessionsDisconnected={false}
        />
      </Popover>
    );
    expect(screen.getByRole("button", { name: "Newer" })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "Older" }));
    expect(onChange).toHaveBeenCalledWith(2);
    expect(onAcknowledge).not.toHaveBeenCalled();
  });

  it("Should keep Newer available when the last notification on an older page disappears", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(
      <AttentionBell
        loading={false}
        page={{ number: 2, canAdvance: false, onChange }}
        onSelect={vi.fn()}
        sections={{ needsYou: [], finished: [] }}
        sessionsDisconnected={false}
      />
    );
    expect(screen.queryByTestId("os-bell-empty")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Clear all" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Newer" }));
    expect(onChange).toHaveBeenCalledWith(1);
  });

  it("Should render only populated sections — no empty headers", () => {
    renderBell({ needsYou: [sessionRow()] });

    expect(screen.getByTestId("os-bell-needs-you")).toBeInTheDocument();
    expect(screen.queryByTestId("os-bell-finished")).not.toBeInTheDocument();
    expect(screen.getByText("compozy")).toBeInTheDocument();
    expect(screen.getByText("Claude — Should I drop the legacy column?")).toBeInTheDocument();
  });

  it("Should wait in one busy region instead of saying all quiet while notifications load", () => {
    render(
      <AttentionBell
        loading
        onSelect={vi.fn()}
        sections={{ needsYou: [], finished: [] }}
        sessionsDisconnected={false}
      />
    );

    expect(screen.getByRole("status")).toHaveTextContent("Loading notifications");
    expect(screen.queryByRole("button", { name: "Clear all" })).not.toBeInTheDocument();
    expect(screen.queryByTestId("os-bell-empty")).not.toBeInTheDocument();
  });

  it("Should keep loaded rows through a refresh instead of replacing them with the placeholder", () => {
    render(
      <AttentionBell
        loading
        onSelect={vi.fn()}
        sections={{ needsYou: [sessionRow()], finished: [] }}
        sessionsDisconnected={false}
      />
    );

    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(screen.getByTestId("os-bell-needs-you")).toBeInTheDocument();
  });

  it("Should keep finished-unseen work in its own section", () => {
    renderBell({
      needsYou: [sessionRow()],
      finished: [sessionRow({ id: "sess-done", badge: "done", title: "Release notes draft" })],
    });

    expect(screen.getByTestId("os-bell-needs-you")).toBeInTheDocument();
    expect(screen.getByTestId("os-bell-finished")).toBeInTheDocument();
    expect(screen.getByText("Release notes draft")).toBeInTheDocument();
  });

  it("Should acknowledge individual and all notifications without opening source work", async () => {
    const user = userEvent.setup();
    const row = sessionRow({ notificationId: "occurrence-1", badge: "done" });
    const onSelect = vi.fn();
    const onAcknowledge = vi.fn();
    render(
      <AttentionBell
        sections={{ needsYou: [], finished: [row] }}
        total={230}
        loading={false}
        onSelect={onSelect}
        onAcknowledge={onAcknowledge}
        sessionsDisconnected={false}
      />
    );
    await user.click(screen.getByRole("button", { name: `Mark ${row.title} as read` }));
    expect(onAcknowledge).toHaveBeenCalledWith(row);
    await user.click(screen.getByRole("button", { name: "Clear all" }));
    expect(onAcknowledge).toHaveBeenLastCalledWith();
    expect(onSelect).not.toHaveBeenCalled();
    expect(screen.getByText("1 of 230 shown")).toBeInTheDocument();
  });

  it("Should retain failed rows and expose the acknowledgement error", () => {
    const row = sessionRow({ notificationId: "occurrence-1" });
    const { rerender } = render(
      <AttentionBell
        sections={{ needsYou: [row], finished: [] }}
        loading={false}
        pending
        onSelect={vi.fn()}
        onAcknowledge={vi.fn()}
        sessionsDisconnected={false}
      />
    );
    expect(screen.getByRole("button", { name: `Mark ${row.title} as read` })).toBeDisabled();
    rerender(
      <AttentionBell
        sections={{ needsYou: [row], finished: [] }}
        loading={false}
        error="Could not clear notifications"
        onSelect={vi.fn()}
        onAcknowledge={vi.fn()}
        sessionsDisconnected={false}
      />
    );
    expect(screen.getByRole("alert")).toHaveTextContent("Could not clear notifications");
    expect(screen.getByText(row.title)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Clear all" })).toBeEnabled();
  });

  it("Should keep a muted workspace's row listed and mark the silence (US-015.AC-1)", () => {
    renderBell({ needsYou: [sessionRow({ muted: true })] });

    const row = screen.getByTestId("os-attention-session-sess-1");
    expect(row).toHaveAttribute("data-muted", "true");
    expect(screen.getByLabelText("Notifications muted")).toBeInTheDocument();
  });

  it("Should keep a stale row activatable as a fallback jump (US-005.EC-2)", async () => {
    const user = userEvent.setup();
    const row = sessionRow({ stale: true });
    const onSelect = renderBell({ needsYou: [row] });

    const rendered = screen.getByTestId("os-attention-session-sess-1");
    expect(rendered).toHaveAttribute("data-stale", "true");

    await user.click(rendered);
    expect(onSelect).toHaveBeenCalledWith(row);
  });

  it("Should group scripts to approve above Needs you and act on them without acknowledging (#1258)", async () => {
    const script: ScriptApprovalItem = {
      key: "default\nmerge-train\nmerge-candidates\nsha256:abc",
      agentName: "merge-train",
      agentLabel: "Merge Train",
      script: "merge-candidates",
      sha256: "sha256:abc",
      workspace: "ws-compozy",
      profile: "default",
    };
    const onApprove = vi.fn();
    const onReview = vi.fn();
    const onAcknowledge = vi.fn();
    const user = userEvent.setup();
    render(
      <Popover open>
        <AttentionBell
          loading={false}
          onAcknowledge={onAcknowledge}
          onSelect={vi.fn()}
          scriptCount={1}
          scripts={
            <ScriptApprovalsBellSection
              approving={null}
              items={[script]}
              onApprove={onApprove}
              onReview={onReview}
            />
          }
          sections={{ needsYou: [sessionRow()], finished: [] }}
          sessionsDisconnected={false}
        />
      </Popover>
    );

    const scripts = screen.getByTestId("os-bell-scripts");
    expect(scripts.compareDocumentPosition(screen.getByTestId("os-bell-needs-you"))).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING
    );
    expect(within(scripts).getByText("Scripts to approve")).toBeInTheDocument();
    expect(within(scripts).getByText("Merge Train")).toBeInTheDocument();
    await user.click(
      within(scripts).getByRole("button", { name: "Approve merge-candidates for Merge Train" })
    );
    expect(onApprove).toHaveBeenCalledWith(script);
    await user.click(within(scripts).getByRole("button", { name: "Review in Heartbeat" }));
    expect(onReview).toHaveBeenCalledWith(script);
    expect(onAcknowledge).not.toHaveBeenCalled();
  });

  it("Should list a device that waits for its confirmation, and not read as all quiet", async () => {
    const user = userEvent.setup();
    const confirm = vi.fn();
    const approver = pendingApproverFixture();
    const device = {
      computerId: "local",
      computerName: "Mac Studio",
      keyId: approver.key_id,
      name: approver.name,
      code: approver.code ?? "",
      approver,
    };
    render(
      <Popover open>
        <AttentionBell
          deviceCount={1}
          devices={
            <DeviceConfirmationsBellSection
              busyKeyId={null}
              checking={false}
              confirm={confirm}
              devices={[device]}
              error={null}
              failedKeyId={null}
              refuse={vi.fn()}
            />
          }
          loading={false}
          onSelect={vi.fn()}
          sections={{ needsYou: [], finished: [] }}
          sessionsDisconnected={false}
        />
      </Popover>
    );

    const section = within(screen.getByTestId("os-bell-credential-devices"));
    expect(section.getByText("Let MacBook Pro approve passwords?")).toBeInTheDocument();
    expect(screen.queryByTestId("os-bell-empty")).not.toBeInTheDocument();
    await user.click(section.getByRole("button", { name: "Codes match" }));
    expect(confirm).toHaveBeenCalledWith(device);
  });

  it("Should not read as all quiet while only a script waits", () => {
    render(
      <Popover open>
        <AttentionBell
          loading={false}
          onSelect={vi.fn()}
          scriptCount={1}
          scripts={<span>waiting script</span>}
          sections={{ needsYou: [], finished: [] }}
          sessionsDisconnected={false}
        />
      </Popover>
    );

    expect(screen.queryByTestId("os-bell-empty")).not.toBeInTheDocument();
  });

  it("Should say it can't update instead of all quiet when the scripts list never loaded", () => {
    render(
      <Popover open>
        <AttentionBell
          loading={false}
          onSelect={vi.fn()}
          scriptsUnavailable
          sections={{ needsYou: [], finished: [] }}
          sessionsDisconnected={false}
        />
      </Popover>
    );

    expect(screen.queryByTestId("os-bell-empty")).not.toBeInTheDocument();
    expect(screen.getByTestId("os-bell-disconnected")).toHaveTextContent(
      "Some notifications can't update right now."
    );
  });

  it("Should render the quiet state at zero attention (US-005.EC-1)", () => {
    renderBell();

    expect(screen.getByTestId("os-bell-empty")).toBeInTheDocument();
    expect(screen.getByText("All quiet")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Clear all" })).not.toBeInTheDocument();
    expect(screen.queryByTestId("os-attention-loop-node-waiting")).not.toBeInTheDocument();
  });

  it("Should say plainly that a disconnected source can't update", () => {
    render(
      <Popover open>
        <AttentionBell
          loading={false}
          onSelect={vi.fn()}
          sections={{ needsYou: [sessionRow({ stale: true })], finished: [] }}
          sessionsDisconnected
        />
      </Popover>
    );

    expect(screen.getByTestId("os-bell-disconnected")).toHaveTextContent(
      "Some notifications can't update right now."
    );
  });

  it("Should translate Loop states and request kinds when the language changes", () => {
    const sections: OsAttentionSections = {
      needsYou: [
        WAITING,
        ATTENTION,
        LOOP_REQUEST,
        { ...LOOP_REQUEST, id: "ask", requestKind: "ask" },
      ],
      finished: [],
    };
    const bell = (locale: "en" | "pt-BR") => (
      <LocaleProvider locale={locale}>
        <AttentionBell
          loading={false}
          onSelect={vi.fn()}
          sections={sections}
          sessionsDisconnected={false}
        />
      </LocaleProvider>
    );
    const view = render(bell("en"));
    expect(screen.getByText("Waiting for your answer")).toBeInTheDocument();
    expect(screen.getByText("Needs attention")).toBeInTheDocument();
    expect(screen.getByText("release-train — Question")).toBeInTheDocument();
    view.rerender(bell("pt-BR"));
    expect(screen.getByText("Aguarda sua resposta")).toBeInTheDocument();
    expect(screen.getByText("Requer atenção")).toBeInTheDocument();
    expect(screen.getByText("release-train — Revisão solicitada")).toBeInTheDocument();
    expect(screen.getByText("release-train — Pergunta")).toBeInTheDocument();
  });

  it("Should render probed loop-node rows and deep-link through onSelect", async () => {
    const user = userEvent.setup();
    const onSelect = renderBell({ needsYou: [WAITING, ATTENTION] });

    await user.click(screen.getByTestId("os-attention-loop-node-waiting"));
    expect(onSelect).toHaveBeenCalledWith(WAITING);

    await user.click(screen.getByTestId("os-attention-loop-node-attention"));
    expect(onSelect).toHaveBeenCalledWith(ATTENTION);
  });

  it("Should render and activate a workspace-labeled loop request with kind, loop, and age", async () => {
    const user = userEvent.setup();
    const onSelect = renderBell({ needsYou: [LOOP_REQUEST] });

    const row = screen.getByTestId(`os-attention-loop-request-${LOOP_REQUEST.id}`);
    expect(row).toHaveTextContent("publish");
    expect(row).toHaveTextContent("release-train — Review requested");
    expect(row).toHaveTextContent("release");
    const times = within(row).getAllByRole("time");
    expect(times).toHaveLength(2);
    expect(times[0]).toHaveAttribute("data-mode", "compact");
    expect(times[0]).toHaveAttribute("title");
    expect(times[1]).toHaveAttribute("data-mode", "relative");

    await user.click(row);
    expect(onSelect).toHaveBeenCalledWith(LOOP_REQUEST);
  });

  it("Should render and activate a terminal input row with requester and workspace", async () => {
    const user = userEvent.setup();
    const onSelect = renderBell({ needsYou: [TERMINAL_INPUT] });

    const row = screen.getByTestId(`os-attention-terminal-input-${TERMINAL_INPUT.id}`);
    expect(row).toHaveTextContent("Password requested");
    expect(row).toHaveTextContent("Claude Code — I need the staging database password");
    expect(row).toHaveTextContent("atlas");
    expect(within(row).getByRole("time")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /open terminal/i })).not.toBeInTheDocument();

    await user.click(row);
    expect(onSelect).toHaveBeenCalledWith(TERMINAL_INPUT);
  });

  it("Should mark a layout upgrade read on activation instead of opening anything", async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn();
    const onAcknowledge = vi.fn();
    render(
      <AttentionBell
        sections={{ needsYou: [], finished: [LAYOUT_UPGRADE] }}
        loading={false}
        onSelect={onSelect}
        onAcknowledge={onAcknowledge}
        sessionsDisconnected={false}
      />
    );

    const row = within(screen.getByTestId("os-bell-finished")).getByTestId(
      `os-attention-layout-upgrade-${LAYOUT_UPGRADE.id}`
    );
    expect(screen.queryByTestId("os-bell-needs-you")).not.toBeInTheDocument();
    expect(row).toHaveTextContent("Your windows are now tabs");
    expect(row).toHaveTextContent("4 windows became 2 tabs.");
    expect(row).toHaveTextContent("atlas");
    expect(within(row).getByRole("time")).toBeInTheDocument();

    await user.click(row);
    expect(onAcknowledge).toHaveBeenCalledWith(LAYOUT_UPGRADE);
    expect(onSelect).not.toHaveBeenCalled();
  });

  it("Should hide Clear all when only a retired safety-hook row remains and allow dismissing it individually", async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn();
    const onAcknowledge = vi.fn();
    const { rerender } = render(
      <AttentionBell
        sections={{ needsYou: [RETIRED_SAFETY_HOOK], finished: [] }}
        loading={false}
        onSelect={onSelect}
        onAcknowledge={onAcknowledge}
        sessionsDisconnected={false}
      />
    );

    expect(screen.queryByRole("button", { name: "Clear all" })).not.toBeInTheDocument();
    const row = screen.getByTestId(`os-attention-retired-hook-${RETIRED_SAFETY_HOOK.id}`);
    expect(row).toHaveTextContent("Safety hook retired: task.run.pre_claim");
    expect(row).toHaveTextContent("loop.execution.pre_claim");

    await user.click(row);
    expect(onSelect).toHaveBeenCalledWith(RETIRED_SAFETY_HOOK);

    await user.click(
      screen.getByRole("button", { name: `Mark ${RETIRED_SAFETY_HOOK.title} as read` })
    );
    expect(onAcknowledge).toHaveBeenCalledWith(RETIRED_SAFETY_HOOK);

    rerender(
      <AttentionBell
        sections={{
          needsYou: [sessionRow({ notificationId: "occurrence-1" }), RETIRED_SAFETY_HOOK],
          finished: [],
        }}
        loading={false}
        onSelect={onSelect}
        onAcknowledge={onAcknowledge}
        sessionsDisconnected={false}
      />
    );
    expect(screen.getByRole("button", { name: "Clear all" })).toBeEnabled();
  });

  it("Should label quarantined loop-node rows as Needs a decision", () => {
    const quarantined: OsLoopNodeAttentionRow = {
      kind: "loop-node",
      id: "node-q",
      title: "Release checks — deploy",
      state: "quarantined",
      changedAt: "2026-11-13T09:00:00Z",
    };
    renderBell({ needsYou: [quarantined] });

    const row = screen.getByTestId("os-attention-loop-node-node-q");
    expect(row).toHaveTextContent("Needs a decision");
  });
});
