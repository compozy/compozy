// Suite: SessionLabelMarks & SessionListRow label accessory parity (Q16, _uiux.md §B)
// Invariant: Root rows render inline marks with full accessible names; context-only roots and
//            rows in multi-selection mode render read-only marks with no picker editor; descendants
//            never render marks.
// Owning layer: component (systems/session/components/session-list & session-labels)
import { Profiler } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { UIProvider } from "@compozy/ui";

import { SessionLabelGroupsContext } from "../../contexts/session-label-groups-context-value";
import {
  SessionLabelPickerContext,
  type SessionLabelPickerOpenRequest,
} from "../../contexts/session-label-picker-context-value";
import { SessionListRow } from "../session-list/session-list-row";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionPayload } from "../../types";
import {
  publishSessionTerminalInputWaiting,
  withTerminalInputWaiting,
} from "../../lib/session-terminal-input-waiting";
import { sessionLifecycleActionsFixture } from "../../mocks/session-row-fixtures";
import type { SessionLabelGroupPayload, SessionLabelPayload } from "../../lib/session-labels-types";

const GROUPS: SessionLabelGroupPayload[] = [
  { id: "g-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
  { id: "g-area", name: "Area", name_key: "area", mode: "multiple", position: 1 },
];

const LABELS: SessionLabelPayload[] = [
  {
    id: "l-normal",
    name: "Normal",
    name_key: "normal",
    color: "#3B82F6",
    group_id: "g-prio",
    position: 2,
    archived: false,
  },
  {
    id: "l-web",
    name: "Web",
    name_key: "web",
    color: "#10B981",
    group_id: "g-area",
    position: 0,
    archived: false,
  },
  {
    id: "l-release",
    name: "Release",
    name_key: "release",
    color: "#0EA5E9",
    group_id: null,
    position: 0,
    archived: false,
  },
];

function renderRow(
  overrides: {
    sessionOverrides?: Partial<SessionPayload>;
    contextRow?: boolean;
    selectionMode?: boolean;
  } = {}
) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const openPicker = vi.fn<(req: SessionLabelPickerOpenRequest) => void>();
  const session: SessionPayload = {
    ...primarySessionFixture,
    id: "sess-root-1",
    name: "Update docs",
    profile_name: "default",
    session_labels: LABELS,
    label_root_id: "sess-root-1",
    lineage: undefined,
    ...overrides.sessionOverrides,
  };

  const selection = overrides.selectionMode
    ? {
        mode: true,
        selectedIds: new Set(["sess-root-1"]),
        toggle: vi.fn(),
        toggleRange: vi.fn(),
        selectOnly: vi.fn(),
        clear: vi.fn(),
      }
    : undefined;

  const onRender = vi.fn();
  const view = render(
    <QueryClientProvider client={qc}>
      <UIProvider reducedMotion="never" skipAnimations>
        <SessionLabelGroupsContext value={() => GROUPS}>
          <SessionLabelPickerContext value={openPicker}>
            <Profiler id="session-row" onRender={onRender}>
              <SessionListRow
                session={session}
                contextRow={overrides.contextRow}
                selection={selection}
                onSelect={vi.fn()}
                sessionActions={sessionLifecycleActionsFixture()}
                testIdPrefix="parity"
              />
            </Profiler>
          </SessionLabelPickerContext>
        </SessionLabelGroupsContext>
      </UIProvider>
    </QueryClientProvider>
  );

  return { view, openPicker, qc, onRender };
}

// Invariant: a session row shows the needs-you mark while a terminal of its session waits, keeps
// the reason of a session that already needs the operator, and never marks another computer's row.
describe("SessionListRow terminal attention", () => {
  afterEach(() => act(() => publishSessionTerminalInputWaiting([])));

  const badge = () =>
    screen.getByTestId("parity-session-sess-root-1").querySelector("[data-badge]");

  it("Should show and clear the mark with the request", () => {
    renderRow({ sessionOverrides: { badge: "running" } });
    expect(badge()).not.toHaveAttribute("data-badge", "waiting-for-input");

    act(() => publishSessionTerminalInputWaiting(["sess-root-1"]));
    expect(badge()).toHaveAttribute("data-badge", "waiting-for-input");

    act(() => publishSessionTerminalInputWaiting([]));
    expect(badge()).not.toHaveAttribute("data-badge", "waiting-for-input");
  });

  it("Should render only changes to the row's own terminal attention", () => {
    const { onRender } = renderRow({ sessionOverrides: { badge: "running" } });
    onRender.mockClear();
    act(() => publishSessionTerminalInputWaiting(["other"]));
    expect(onRender).not.toHaveBeenCalled();
    act(() => publishSessionTerminalInputWaiting(["sess-root-1", "other"]));
    expect(badge()).toHaveAttribute("data-badge", "waiting-for-input");
    expect(onRender).toHaveBeenCalled();
    onRender.mockClear();
    act(() => publishSessionTerminalInputWaiting(["sess-root-1"]));
    expect(onRender).not.toHaveBeenCalled();
  });

  it("Should keep the session's own reason and leave a remote session alone", () => {
    const failed: SessionPayload = { ...primarySessionFixture, id: "sess-root-1", badge: "failed" };
    const remote: SessionPayload = { ...failed, badge: "running", computerId: "cmp_devbox" };
    expect(withTerminalInputWaiting(failed, true)).toBe(failed);
    expect(withTerminalInputWaiting(remote, true)).toBe(remote);
  });
});

describe("SessionListRow inline label marks parity", () => {
  it("Should open the root label picker with full accessible names and row-actions fallback anchor", async () => {
    const user = userEvent.setup();
    const { openPicker, qc } = renderRow();

    const marks = screen.getByTestId("parity-labels-marks-sess-root-1");
    expect(marks).toHaveAttribute(
      "aria-label",
      "Edit labels, Priority, Normal, Area, Web, Release"
    );
    expect(marks).toHaveAttribute("aria-haspopup", "dialog");

    await user.click(marks);
    expect(openPicker).toHaveBeenCalledTimes(1);
    const req = openPicker.mock.calls[0]?.[0];
    expect(req?.anchorElement?.()).toBe(marks);
    expect(req?.fallbackAnchorElement?.()).toBe(
      screen.getByTestId("session-row-actions-sess-root-1")
    );
    qc.clear();
  });

  it("Should keep marks read-only without opening the picker on context-only roots", async () => {
    const user = userEvent.setup();
    const { openPicker, qc } = renderRow({
      contextRow: true,
      sessionOverrides: { listContext: true },
    });

    const marks = screen.getByTestId("parity-labels-marks-sess-root-1");
    expect(marks).toHaveAttribute("aria-label", "Labels, Priority, Normal, Area, Web, Release");
    expect(marks).not.toHaveAttribute("aria-haspopup");

    await user.click(marks);
    expect(openPicker).not.toHaveBeenCalled();
    qc.clear();
  });

  it("Should keep marks read-only without opening the picker during multi-selection mode", async () => {
    const user = userEvent.setup();
    const { openPicker, qc } = renderRow({ selectionMode: true });

    const marks = screen.getByTestId("parity-labels-marks-sess-root-1");
    expect(marks).toHaveAttribute("aria-label", "Labels, Priority, Normal, Area, Web, Release");
    expect(marks).not.toHaveAttribute("aria-haspopup");

    await user.click(marks);
    expect(openPicker).not.toHaveBeenCalled();
    qc.clear();
  });

  it("Should render no label marks on descendant sessions", () => {
    const { qc } = renderRow({
      sessionOverrides: {
        id: "sess-child-1",
        label_root_id: "sess-root-1",
        lineage: {
          parent_session_id: "sess-root-1",
          root_session_id: "sess-root-1",
          kind: "spawn",
          spawn_depth: 1,
          auto_stop_on_parent: false,
          notify_creator: false,
          permission_policy: { mcp_servers: [], skills: [], tools: [], workspace_paths: [] },
          spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
        },
      },
    });

    expect(screen.queryByTestId("parity-labels-marks-sess-child-1")).not.toBeInTheDocument();
    qc.clear();
  });
});
