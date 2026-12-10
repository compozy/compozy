import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";
import { submitSurfaceAction } from "@/systems/session/adapters/surface-action-api";
import { SessionSurfaceScopeProvider } from "../surface-scope";
import { SessionSurfacePart } from "../session-surface-part";
import { SurfaceMarkdown } from "../markdown";
import type { SurfacePayload } from "@/systems/session/lib/surface-payload";

vi.mock("@/systems/session/adapters/surface-action-api", () => ({
  submitSurfaceAction: vi.fn(),
}));

// Suite: the A2UI surface renderer over the closed compozy/ui/v1 catalog.
// Invariant: the renderer draws only catalog components, renders no HTML or
// links, keeps input edits local, and hides raw props for unknown components.
// Owning layer: surface renderer. Boundary OUT: the surface-action adapter.

const ROOT_COLUMN: SurfacePayload["components"] = [
  { id: "root", component: "Column", children: ["text"] },
  { id: "text", component: "Text", text: "2 pessoas, 19:00" },
];

function payload(overrides: Partial<SurfacePayload> = {}): SurfacePayload {
  return {
    surface_id: "booking",
    revision: 1,
    catalog_id: "compozy/ui/v1",
    components: ROOT_COLUMN,
    data_model: {},
    ...overrides,
  };
}

describe("SurfaceMarkdown", () => {
  it("Should render simple markdown without HTML or links", () => {
    render(
      <SurfaceMarkdown text="# Título\n**negrito** e <script>alert(1)</script> e [link](https://x)" />
    );
    expect(screen.getByText(/Título/)).toBeInTheDocument();
    expect(document.querySelector("script")).toBeNull();
    expect(document.querySelector("a")).toBeNull();
  });
});

describe("SessionSurfacePart", () => {
  it("Should preserve input focus when a surface revision updates", async () => {
    const components: SurfacePayload["components"] = [
      { id: "root", component: "Column", children: ["input", "text"] },
      { id: "input", component: "TextField", label: "Name", value: { "@path": "/name" } },
      { id: "text", component: "Text", text: "First" },
    ];
    const view = render(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart data={payload({ components, data_model: { name: "Ana" } })} />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    const input = screen.getByRole("textbox", { name: "Name" });
    input.focus();
    view.rerender(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart
            data={payload({
              revision: 2,
              components: components.map(component =>
                component.id === "text" ? { ...component, text: "Updated" } : component
              ),
              data_model: { name: "Ana" },
            })}
          />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    expect(await screen.findByText("Updated")).toBeInTheDocument();
    expect(input).toHaveFocus();
  });
  it("Should submit the edited model through the official action boundary", async () => {
    vi.mocked(submitSurfaceAction).mockResolvedValueOnce({
      status: "queued",
      delivery: "queued",
      idempotency_key: "key",
      message_id: "message",
      queue_entry_id: "entry-1",
      queue_position: 2,
      replayed: false,
    });
    const data = payload({
      data_model: { name: "Ana" },
      components: [
        { id: "root", component: "Column", children: ["input", "button"] },
        { id: "input", component: "TextField", label: "Name", value: { "@path": "/name" } },
        {
          id: "button",
          component: "Button",
          child: "label",
          action: { event: { name: "confirm", context: { name: { "@path": "/name" } } } },
        },
        { id: "label", component: "Text", text: "Confirm" },
      ],
    });
    render(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart data={data} />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    fireEvent.change(screen.getByRole("textbox", { name: "Name" }), { target: { value: "Bia" } });
    fireEvent.click(screen.getByRole("button", { name: "Confirm" }));
    await waitFor(() =>
      expect(submitSurfaceAction).toHaveBeenCalledWith(
        "workspace",
        "session",
        "booking",
        expect.objectContaining({
          expected_revision: 1,
          action: expect.objectContaining({
            action: expect.objectContaining({
              name: "confirm",
              sourceComponentId: "button",
              context: { name: "Bia" },
            }),
          }),
        })
      )
    );
    expect(await screen.findByText(/queued at position 2/)).toBeInTheDocument();
  });

  it("Should admit only one action while a submission is pending", async () => {
    vi.mocked(submitSurfaceAction).mockReset();
    let complete: ((value: Awaited<ReturnType<typeof submitSurfaceAction>>) => void) | undefined;
    vi.mocked(submitSurfaceAction).mockImplementationOnce(
      () =>
        new Promise(resolve => {
          complete = resolve;
        })
    );
    const data = payload({
      components: [
        { id: "root", component: "Button", child: "label", action: { event: { name: "confirm" } } },
        { id: "label", component: "Text", text: "Confirm" },
      ],
    });
    render(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart data={data} />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    const button = screen.getByRole("button", { name: "Confirm" });
    fireEvent.click(button);
    fireEvent.click(button);
    await waitFor(() => expect(submitSurfaceAction).toHaveBeenCalledTimes(1));
    const finish = complete;
    if (!finish) throw new Error("submission did not start");
    await act(async () =>
      finish({
        status: "accepted",
        delivery: "direct",
        idempotency_key: "key",
        message_id: "message",
        queue_position: 0,
        replayed: false,
      })
    );
    expect(await screen.findByText("confirm sent to the session.")).toBeInTheDocument();
  });

  it("Should report accepted actions without calling them queued", async () => {
    vi.mocked(submitSurfaceAction).mockResolvedValueOnce({
      status: "accepted",
      delivery: "direct",
      idempotency_key: "key",
      message_id: "message",
      queue_position: 0,
      replayed: false,
    });
    const data = payload({
      components: [
        { id: "root", component: "Button", child: "label", action: { event: { name: "confirm" } } },
        { id: "label", component: "Text", text: "Confirm" },
      ],
    });
    render(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart data={data} />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    fireEvent.click(screen.getByRole("button", { name: "Confirm" }));
    expect(await screen.findByText("confirm sent to the session.")).toBeInTheDocument();
    expect(screen.queryByText(/queued/)).toBeNull();
  });

  it("Should render a deleted surface as nothing", () => {
    const { container } = render(<SessionSurfacePart data={payload({ deleted: true })} />);
    expect(container).toBeEmptyDOMElement();
  });

  it("Should render a truncated surface as a marker, not the payload", () => {
    render(<SessionSurfacePart data={payload({ truncated: true, marker: "surface truncated" })} />);
    expect(screen.getByText(/too large to display/)).toBeInTheDocument();
  });

  it("Should disable actions when there is no owning session scope", () => {
    render(<SessionSurfacePart data={payload()} />);
    const button = document.querySelector("button");
    expect(button).toBeNull();
  });
});
