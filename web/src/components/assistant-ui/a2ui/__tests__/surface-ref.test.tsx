import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";
import { SubagentNavigationContext } from "@/systems/session/contexts/session-subagents-context-value";
import type { SurfaceRefPayload } from "@/systems/session/lib/surface-ref-payload";
import { SessionSurfaceRefPart } from "../session-surface-ref-part";
import { SessionSurfaceScopeProvider } from "../surface-scope";

// Suite: a hosted subagent surface reference.
// Invariant: the parent renders identity only and opens the child session;
// it never copies the child's components or state.
// Owning layer: transcript surface reference card. Boundary OUT: session navigation.

function ref(overrides: Partial<SurfaceRefPayload> = {}): SurfaceRefPayload {
  return { child_session_id: "sess-child", surface_id: "booking", revision: 3, ...overrides };
}

describe("SessionSurfaceRefPart", () => {
  it("Should open the owning child session without rendering child content", () => {
    const openSession = vi.fn();
    render(
      <UIProvider>
        <SessionSurfaceScopeProvider sessionId="sess-parent" workspaceId="workspace">
          <SubagentNavigationContext value={{ openSession }}>
            <SessionSurfaceRefPart data={ref()} />
          </SubagentNavigationContext>
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );

    expect(screen.getByText(/booking · revision 3/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Open subagent session" }));
    expect(openSession).toHaveBeenCalledWith(
      { sessionId: "sess-child", agentName: "", workspaceId: "workspace", computerId: "local" },
      { newWindow: false }
    );
  });

  it("Should hide a deleted reference", () => {
    const { container } = render(
      <UIProvider>
        <SessionSurfaceRefPart data={ref({ deleted: true })} />
      </UIProvider>
    );
    expect(container).toBeEmptyDOMElement();
  });
});
