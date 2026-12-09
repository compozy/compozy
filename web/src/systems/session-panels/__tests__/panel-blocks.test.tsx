// Suite: panel block registry and panel list (US-029, US-032, UT-044)
// Invariant: every block goes through the one registry; an unknown block draws its fallback or a
// quiet placeholder; a block that throws on bad data shows its own error state while its siblings
// still draw; a panel that leaves the list (extension disabled) loses its toggle and closes.
// Boundary IN: registry, block view and boundary, useSessionPanelsHost with the list adapter
// mocked at its I/O boundary.
// Boundary OUT: transport and frames (panel session suite), the right-region store (its suite).

import { UIProvider } from "@compozy/ui";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { listSessionPanels } from "../adapters/session-panels-api";
import {
  PanelBlockHostContext,
  type PanelBlockHost,
} from "../components/blocks/panel-block-context";
import { SUPPORTED_PANEL_BLOCKS } from "../components/blocks/panel-block-registry";
import { PanelBlockList } from "../components/blocks/panel-block-view";
import { useSessionPanelsHost } from "../hooks/use-session-panels-host";
import { FIXTURE_PANEL } from "../mocks/panel-fixtures";
import { createPanelActionStore } from "../stores/panel-action-store";
import { sessionRightRegion, sessionRightRegionStore } from "../stores/right-region-store";
import type { PanelBlock } from "../types";

vi.mock("../adapters/session-panels-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../adapters/session-panels-api")>()),
  listSessionPanels: vi.fn(),
}));

function blockHost(): PanelBlockHost {
  return {
    extensionName: "release-checks",
    actions: createPanelActionStore(),
    runAction: vi.fn(async () => true),
    renderBlocks: blocks => <PanelBlockList blocks={blocks} />,
    headerCondensed: false,
  };
}

function renderBlocks(blocks: PanelBlock[]) {
  return render(
    <UIProvider>
      <PanelBlockHostContext value={blockHost()}>
        <PanelBlockList blocks={blocks} />
      </PanelBlockHostContext>
    </UIProvider>
  );
}

describe("panel block registry [UT-044]", () => {
  beforeEach(() => {
    vi.spyOn(console, "error").mockImplementation(() => undefined);
  });
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("Should advertise only the block types it draws", () => {
    expect(SUPPORTED_PANEL_BLOCKS).toEqual(
      expect.arrayContaining([
        "header",
        "tabs",
        "form",
        "composer",
        "empty",
        "list",
        "attention",
        "feed",
      ])
    );
    for (const later of ["timeline", "graph", "media_strip", "compare"]) {
      expect(SUPPORTED_PANEL_BLOCKS).not.toContain(later);
    }
  });

  it("Should draw the fallback of an unknown block", () => {
    renderBlocks([
      {
        type: "sparkline_v9",
        fallback: { type: "text", text: "Throughput rose 12% today" },
      },
    ]);

    expect(screen.getByText("Throughput rose 12% today")).toBeInTheDocument();
    expect(screen.queryByTestId("panel-unsupported-block")).toBeNull();
  });

  it("Should draw the placeholder for an unknown block with no fallback", () => {
    renderBlocks([{ type: "sparkline_v9" }, { type: "text", text: "Still here" }]);

    const placeholder = screen.getByTestId("panel-unsupported-block");
    expect(placeholder).toHaveAttribute("data-block-type", "sparkline_v9");
    expect(placeholder).toHaveTextContent("release-checks");
    expect(screen.getByText("Still here")).toBeInTheDocument();
  });

  it("Should isolate a block that throws on bad data and keep its siblings", () => {
    const bad = { bad: true } as unknown as string;
    renderBlocks([
      { type: "text", text: "Before" },
      { type: "text", spans: [{ type: "text", text: bad }] },
      { type: "banner", tone: "attention", text: "After" },
    ]);

    expect(screen.getByTestId("panel-invalid-block")).toHaveAttribute("data-block-type", "text");
    expect(screen.getByText("Before")).toBeInTheDocument();
    expect(screen.getByText("After")).toBeInTheDocument();
  });
});

function HostProbe() {
  const host = useSessionPanelsHost({
    workspaceId: "ws-alpha",
    sessionId: "sess-disable",
    enabled: true,
    attachmentToken: "token",
  });
  return (
    <div>
      {host.panelsControl}
      <span data-testid="open-panel">{host.extensionPanel?.title ?? "none"}</span>
    </div>
  );
}

describe("panel list [UT-044]", () => {
  it("Should remove the toggle and close the panel when its extension is disabled", async () => {
    const list = vi.mocked(listSessionPanels);
    list.mockResolvedValueOnce({ panels: [FIXTURE_PANEL] });
    sessionRightRegionStore.trigger.opened({
      sessionId: "sess-disable",
      kind: "extension",
      panel: FIXTURE_PANEL.id,
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <UIProvider>
        <QueryClientProvider client={client}>
          <HostProbe />
        </QueryClientProvider>
      </UIProvider>
    );

    expect(
      await screen.findByTestId(`session-panel-toggle-${FIXTURE_PANEL.id}`)
    ).toBeInTheDocument();
    expect(screen.getByTestId("open-panel")).toHaveTextContent("Release checks");

    list.mockResolvedValueOnce({ panels: [] });
    await act(() => client.refetchQueries());

    await waitFor(() =>
      expect(screen.queryByTestId(`session-panel-toggle-${FIXTURE_PANEL.id}`)).toBeNull()
    );
    expect(screen.getByTestId("open-panel")).toHaveTextContent("none");
    expect(sessionRightRegion("sess-disable")).toMatchObject({ kind: "none" });
  });
});
