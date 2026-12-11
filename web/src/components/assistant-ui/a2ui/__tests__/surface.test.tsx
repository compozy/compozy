import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";
import { submitSurfaceAction } from "@/systems/session/adapters/surface-action-api";
import { SessionSurfaceScopeProvider } from "../surface-scope";
import { SessionThreadReadOnlyProvider } from "../../session-thread-read-only-provider";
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
        }),
        undefined,
        "local"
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

  it("Should disable and not dispatch a surface action in a read-only transcript", async () => {
    vi.mocked(submitSurfaceAction).mockReset();
    const data = payload({
      components: [
        { id: "root", component: "Button", child: "label", action: { event: { name: "confirm" } } },
        { id: "label", component: "Text", text: "Confirm" },
      ],
    });
    render(
      <UIProvider>
        <SessionThreadReadOnlyProvider readOnly>
          <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
            <SessionSurfacePart data={data} />
          </SessionSurfaceScopeProvider>
        </SessionThreadReadOnlyProvider>
      </UIProvider>
    );
    const button = screen.getByRole("button", { name: "Confirm" });
    expect(button.closest("fieldset")).toBeDisabled();
    fireEvent.click(button);
    await act(async () => {});
    expect(submitSurfaceAction).not.toHaveBeenCalled();
    // The surface stays visible for inspection.
    expect(screen.getByText("Confirm")).toBeInTheDocument();
  });

  it("Should address surface actions at the owning remote computer", async () => {
    vi.mocked(submitSurfaceAction).mockReset();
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
        <SessionSurfaceScopeProvider
          computerId="remote-1"
          workspaceId="workspace"
          sessionId="session"
        >
          <SessionSurfacePart data={data} />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    fireEvent.click(screen.getByRole("button", { name: "Confirm" }));
    await waitFor(() =>
      expect(submitSurfaceAction).toHaveBeenCalledWith(
        "workspace",
        "session",
        "booking",
        expect.objectContaining({ idempotency_key: expect.any(String) }),
        undefined,
        "remote-1"
      )
    );
  });

  it("Should reuse the submission identity when a failed action is retried", async () => {
    vi.mocked(submitSurfaceAction).mockReset();
    vi.mocked(submitSurfaceAction)
      .mockRejectedValueOnce(new Error("network down"))
      .mockResolvedValueOnce({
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
    expect(await screen.findByText("Action not queued")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Confirm" }));
    await waitFor(() => expect(submitSurfaceAction).toHaveBeenCalledTimes(2));
    const first = vi.mocked(submitSurfaceAction).mock.calls[0][3];
    const second = vi.mocked(submitSurfaceAction).mock.calls[1][3];
    expect(second.idempotency_key).toBe(first.idempotency_key);
    expect(second.action.action.timestamp).toBe(first.action.action.timestamp);
    expect(await screen.findByText("confirm sent to the session.")).toBeInTheDocument();
  });

  it("Should preserve an in-progress edit across an unrelated surface update", async () => {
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
    fireEvent.change(input, { target: { value: "Bia" } });
    view.rerender(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart
            data={payload({
              revision: 2,
              components: components.map(component =>
                component.id === "text" ? { ...component, text: "Updated" } : component
              ),
              data_model: { name: "Ana", progress: 20 },
            })}
          />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    expect(await screen.findByText("Updated")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("Bia");
  });

  it("Should disable actions when there is no owning session scope", () => {
    render(<SessionSurfacePart data={payload()} />);
    const button = document.querySelector("button");
    expect(button).toBeNull();
  });

  it("Should keep an explicit null value instead of deleting it", async () => {
    vi.mocked(submitSurfaceAction).mockResolvedValueOnce({
      status: "accepted",
      delivery: "accepted",
      idempotency_key: "key",
      message_id: "message",
      queue_position: 0,
      replayed: false,
    });
    const components: SurfacePayload["components"] = [
      { id: "root", component: "Column", children: ["button"] },
      {
        id: "button",
        component: "Button",
        child: "label",
        action: { event: { name: "confirm", context: { value: { "@path": "/value" } } } },
      },
      { id: "label", component: "Text", text: "Confirm" },
    ];
    const view = render(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart
            data={payload({ components, data_model: { name: "Ana", value: 1 } })}
          />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    view.rerender(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart
            data={payload({
              revision: 2,
              components,
              data_model: { name: "Ana", value: null },
            })}
          />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Confirm" })).toBeInTheDocument()
    );
    fireEvent.click(screen.getByRole("button", { name: "Confirm" }));
    await waitFor(() => expect(submitSurfaceAction).toHaveBeenCalled());
    const submission = vi.mocked(submitSurfaceAction).mock.calls[0][3];
    expect(submission.action.action.context).toEqual({ value: null });
  });

  it("Should keep an unrelated edit when the server changes a key the core forbids", async () => {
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
    fireEvent.change(input, { target: { value: "Bia" } });
    view.rerender(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart
            data={payload({
              revision: 2,
              components,
              data_model: { name: "Ana", constructor: "changed" },
            })}
          />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    expect(await screen.findByText("First")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("Bia");
  });

  it("Should keep an unrelated edit when the server changes an empty key", async () => {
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
    fireEvent.change(input, { target: { value: "Bia" } });
    view.rerender(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart
            data={payload({
              revision: 2,
              components,
              data_model: { name: "Ana", "": "changed" },
            })}
          />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    expect(await screen.findByText("First")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("Bia");
  });

  it("Should not restore a key the server removed when it replaces an ancestor", async () => {
    const components: SurfacePayload["components"] = [
      { id: "root", component: "Column", children: ["name", "extra", "text"] },
      { id: "name", component: "TextField", label: "Name", value: { "@path": "/name" } },
      { id: "extra", component: "TextField", label: "Extra", value: { "@path": "/extra" } },
      { id: "text", component: "Text", text: "First" },
    ];
    const view = render(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart
            data={payload({ components, data_model: { name: "Ana", extra: "kept" } })}
          />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    const input = screen.getByRole("textbox", { name: "Name" });
    fireEvent.change(input, { target: { value: "Bia" } });
    // The server drops "extra" and sets an explicit null on "name", which the
    // official core reads as a deletion, so the whole model is replaced.
    view.rerender(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart
            data={payload({
              revision: 2,
              components,
              data_model: { name: null },
            })}
          />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    expect(await screen.findByText("First")).toBeInTheDocument();
    // The server owns "name" now, so the operator's edit of it is gone.
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("");
    // The key the server removed stays removed: the replacement of the model
    // must not carry it back.
    expect(screen.getByRole("textbox", { name: "Extra" })).toHaveValue("");
  });
});
