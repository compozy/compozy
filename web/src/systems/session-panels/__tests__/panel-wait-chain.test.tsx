// A wait is a recorded dependency. Only typed target and cycle spans participate.
// Exercise the production list and its source links with session reads stubbed at the boundary.
import { UIProvider } from "@compozy/ui";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { primarySessionFixture } from "@/systems/session/mocks/fixtures";

import { PanelBlockList } from "../components/blocks/panel-block-view";
import { PanelBlockHostContext, type PanelBlockHost } from "../contexts/panel-block-context";
import { createPanelActionStore } from "../stores/panel-action-store";
import type { PanelRow } from "../types";

function read(id: string) {
  return {
    data: {
      ...primarySessionFixture,
      id,
      workspace_id: id === "sess-other" ? "elsewhere" : "local",
    },
    error: null,
    fetchStatus: "idle",
  };
}

vi.mock("@/systems/session/hooks/use-sessions", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/hooks/use-sessions")>()),
  useSession: (id: string) => read(id),
  useSessionDetails: (ids: readonly string[]) => ids.map(read),
}));

function report(name: string, target: string, seq: number, cycle: string[] = []): PanelRow {
  return {
    id: "waiting-" + name,
    title: name,
    session_id: "sess-" + name,
    subtitle: "Legacy status",
    detail: [
      {
        type: "text",
        id: "wait-targets-" + name,
        spans: [
          { type: "text", text: "@operator" },
          { type: "mention", name: target },
        ],
      },
      {
        type: "text",
        id: "wait-report-" + name,
        spans: [
          { type: "tab", id: "messages", ref: String(seq), text: "#" + seq },
          { type: "text", text: " Report from " + name },
        ],
      },
      {
        type: "text",
        id: "wait-cycle-" + name,
        spans: cycle.map(member => ({ type: "mention", name: member })),
      },
    ],
  };
}

function show(rows: PanelRow[]) {
  const inspectMember = vi.fn();
  const open = vi.fn();
  const host: PanelBlockHost = {
    workspaceId: "local",
    extensionName: "swarm",
    headerCondensed: false,
    actions: createPanelActionStore(),
    runAction: vi.fn(async () => true),
    renderBlocks: blocks => <PanelBlockList blocks={blocks} />,
    memberSessionId: name => "sess-" + name,
    inspectMember,
    onTabLink: (id, ref) => () => open(id, ref),
  };
  render(
    <UIProvider>
      <PanelBlockHostContext value={host}>
        <PanelBlockList
          blocks={[
            {
              type: "list",
              id: "waiting-chain",
              groups: [{ title: "Waiting", count: rows.length, rows }],
            },
          ]}
        />
      </PanelBlockHostContext>
    </UIProvider>
  );
  return { inspectMember, open };
}

describe("reported waits", () => {
  it("Should follow a cycle in either direction and open the exact report or member", () => {
    const cycle = ["api", "data"];
    const { open, inspectMember } = show([
      report("api", "data", 12, cycle),
      report("data", "api", 17, cycle),
      report("qa", "api", 22),
    ]);
    const waits = screen.getByRole("region", { name: "Reported waits" });
    expect(within(waits).queryByRole("button", { name: "Back" })).toBeNull();
    expect(waits).toHaveTextContent("Cycle detected");
    expect(waits).not.toHaveTextContent("@operator");
    const outgoing = within(waits).getByRole("group", { name: "Waits on" });
    fireEvent.click(within(outgoing).getByRole("button", { name: "Follow data" }));
    expect(waits).toHaveFocus();
    expect(waits).toHaveTextContent("+1 indirect");
    expect(open).not.toHaveBeenCalled();
    const inspect = within(waits).getByRole("button", { name: "Inspect data" });
    fireEvent.click(inspect);
    expect(inspectMember).toHaveBeenCalledWith("sess-data", inspect);
    fireEvent.click(within(waits).getByRole("button", { name: "#17" }));
    expect(open).toHaveBeenCalledWith("messages", "17");
    fireEvent.keyDown(waits, { key: "Escape" });
    const incoming = within(waits).getByRole("group", { name: "Waiting for this member" });
    fireEvent.keyDown(waits, { key: "Home" });
    expect(within(incoming).getByRole("button", { name: "Follow data" })).toHaveFocus();
    fireEvent.click(within(incoming).getByRole("button", { name: "Follow qa" }));
    expect(waits).toHaveTextContent("#22");
    expect(waits).not.toHaveTextContent("Cycle detected");
    fireEvent.click(within(waits).getByRole("button", { name: "Back" }));
    expect(waits).toHaveFocus();
    expect(within(waits).queryByRole("button", { name: "Back" })).toBeNull();
    expect(waits).toHaveTextContent("#12");
  });

  it("Should retain the original list without typed evidence", () => {
    show([{ ...report("qa", "api", 4), detail: undefined }]);
    expect(screen.queryByRole("region", { name: "Reported waits" })).toBeNull();
    expect(screen.getByTestId("panel-list-row-waiting-qa")).toBeVisible();
  });

  it("Should withhold the source of a reporter from another workspace", () => {
    show([report("other", "secret", 4)]);
    expect(screen.queryByRole("region", { name: "Reported waits" })).toBeNull();
    expect(screen.getByText("Session unavailable")).toBeVisible();
    expect(screen.queryByText(/Report from other/)).toBeNull();
  });
});
