import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";
import { cancelQueuedSessionPrompt } from "@/systems/session/adapters/session-input-api";
import { submitSurfaceAction } from "@/systems/session/adapters/surface-action-api";
import { SessionSurfaceScopeProvider } from "../surface-scope";
import { SessionThreadReadOnlyProvider } from "../../session-thread-read-only-provider";
import { SessionSurfacePart } from "../session-surface-part";
import { SurfaceMarkdown } from "../markdown";
import type { SurfacePayload } from "@/systems/session/lib/surface-payload";

vi.mock("@/systems/session/adapters/surface-action-api", () => ({
  submitSurfaceAction: vi.fn(),
}));

vi.mock("@/systems/session/adapters/session-input-api", () => ({
  cancelQueuedSessionPrompt: vi.fn(),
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

  it("Should keep a field the server never carried when it replaces an ancestor", async () => {
    const components: SurfacePayload["components"] = [
      { id: "root", component: "Column", children: ["input", "text"] },
      { id: "input", component: "TextField", label: "Name", value: { "@path": "/name" } },
      { id: "text", component: "Text", text: "First" },
    ];
    const view = render(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart data={payload({ components, data_model: { note: "a" } })} />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    // The operator fills a field the server model never carried.
    const input = screen.getByRole("textbox", { name: "Name" });
    fireEvent.change(input, { target: { value: "Bia" } });
    view.rerender(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart
            data={payload({
              revision: 2,
              components,
              data_model: { note: "a", constructor: "changed" },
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

  it("Should apply a server value the server only started to supply", async () => {
    const components: SurfacePayload["components"] = [
      { id: "root", component: "Column", children: ["name", "text"] },
      { id: "name", component: "TextField", label: "Name", value: { "@path": "/name" } },
      { id: "text", component: "Text", text: "First" },
    ];
    const view = render(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="session" sessionId="session">
          <SessionSurfacePart data={payload({ components, data_model: { note: "a" } })} />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    // The server clears a sibling, which forces the whole model to be replaced,
    // and starts to supply "name" in the same revision. The server owns the
    // value it supplies now, even when the operator had typed one.
    view.rerender(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="session" sessionId="session">
          <SessionSurfacePart
            data={payload({
              revision: 2,
              components,
              data_model: { note: null, name: "Server" },
            })}
          />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    expect(await screen.findByText("First")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("Server");
  });

  it("Should apply the server change to a sibling the ancestor replacement also touched", async () => {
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
            data={payload({ components, data_model: { name: "Ana", extra: "old" } })}
          />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    // The server sets an explicit null on "name", which the official core reads
    // as a deletion, so the whole model is replaced. It also changes "extra" in
    // the same revision, and that server value must survive the replacement.
    view.rerender(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart
            data={payload({
              revision: 2,
              components,
              data_model: { name: null, extra: "new" },
            })}
          />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    expect(await screen.findByText("First")).toBeInTheDocument();
    // The server owns "name" now, so the operator's edit of it is gone.
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("");
    // The sibling the server also changed takes the server's value, not the
    // stale local one.
    expect(screen.getByRole("textbox", { name: "Extra" })).toHaveValue("new");
  });

  it("Should keep the operator edit of a sibling the server did not change", async () => {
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
            data={payload({ components, data_model: { name: "Ana", extra: "old" } })}
          />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    const extra = screen.getByRole("textbox", { name: "Extra" });
    fireEvent.change(extra, { target: { value: "typed" } });
    view.rerender(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart
            data={payload({
              revision: 2,
              components,
              data_model: { name: null, extra: "old" },
            })}
          />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    expect(await screen.findByText("First")).toBeInTheDocument();
    // The server did not change "extra", so the operator's edit of it survives
    // the ancestor replacement.
    expect(screen.getByRole("textbox", { name: "Extra" })).toHaveValue("typed");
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

  it("Should not clear the model when the server removes an unaddressable key", async () => {
    const components: SurfacePayload["components"] = [
      { id: "root", component: "Column", children: ["name", "text"] },
      { id: "name", component: "TextField", label: "Name", value: { "@path": "/name" } },
      { id: "text", component: "Text", text: "First" },
    ];
    // The server model carries an empty key, which an incremental update
    // cannot address on its own: it collapses into the parent path.
    const view = render(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart
            data={payload({ components, data_model: { "": "old", name: "Ana" } })}
          />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("Ana");
    // The server drops the empty key. Replacing the root with the merged
    // object keeps the addressable values instead of clearing the model.
    view.rerender(
      <UIProvider>
        <SessionSurfaceScopeProvider workspaceId="workspace" sessionId="session">
          <SessionSurfacePart
            data={payload({
              revision: 2,
              components,
              data_model: { name: "Ana" },
            })}
          />
        </SessionSurfaceScopeProvider>
      </UIProvider>
    );
    expect(await screen.findByText("First")).toBeInTheDocument();
    // The unrelated value survives: a root replacement with null would have
    // cleared the whole model and the operator's own edit with it.
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("Ana");
  });

  it("Should keep a newer submission identity when an earlier cancellation settles", async () => {
    let releaseCancel: (() => void) | undefined;
    vi.mocked(cancelQueuedSessionPrompt).mockImplementationOnce(
      () =>
        new Promise(resolve => {
          releaseCancel = () =>
            resolve({
              delivery: "none",
              idempotency_key: "key-a",
              message_id: "message-a",
              queue_position: 0,
              replayed: false,
              status: "canceled",
            });
        })
    );
    vi.mocked(submitSurfaceAction)
      .mockResolvedValueOnce({
        status: "queued",
        delivery: "queued",
        idempotency_key: "key-a",
        message_id: "message-a",
        queue_entry_id: "entry-a",
        queue_position: 1,
        replayed: false,
      })
      .mockRejectedValueOnce(new Error("network lost"));

    const data = payload({
      components: [
        { id: "root", component: "Column", children: ["button"] },
        {
          id: "button",
          component: "Button",
          child: "label",
          action: { event: { name: "confirm", context: {} } },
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
    // Action A queues and can be cancelled.
    fireEvent.click(screen.getByRole("button", { name: "Confirm" }));
    await waitFor(() => expect(screen.getByText(/queued/)).toBeInTheDocument());
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(cancelQueuedSessionPrompt).toHaveBeenCalled());

    // Action B is dispatched while A's cancellation is still in flight, and
    // fails with an unknown outcome, so it keeps its identity for a retry.
    fireEvent.click(screen.getByRole("button", { name: "Confirm" }));
    await waitFor(() => expect(screen.getByText("Action not queued")).toBeInTheDocument());
    const second = vi.mocked(submitSurfaceAction).mock.calls[1][3];

    // A's cancellation settles after B is already the owner of the store.
    await act(async () => releaseCancel?.());
    await waitFor(() => expect(screen.getByText("Action not queued")).toBeInTheDocument());

    // The retry of B replays B's own identity, never a new key.
    fireEvent.click(screen.getByRole("button", { name: "Confirm" }));
    await waitFor(() => expect(submitSurfaceAction).toHaveBeenCalledTimes(3));
    const third = vi.mocked(submitSurfaceAction).mock.calls[2][3];
    expect(third.idempotency_key).toBe(second.idempotency_key);
    expect(third.action.action.timestamp).toBe(second.action.action.timestamp);
  });

  it("Should keep a newer queued action when an earlier cancellation fails", async () => {
    let releaseCancel: (() => void) | undefined;
    vi.mocked(cancelQueuedSessionPrompt).mockImplementationOnce(
      () =>
        new Promise((_resolve, reject) => {
          releaseCancel = () => reject(new Error("cancel lost"));
        })
    );
    vi.mocked(submitSurfaceAction)
      .mockResolvedValueOnce({
        status: "queued",
        delivery: "queued",
        idempotency_key: "key-a",
        message_id: "message-a",
        queue_entry_id: "entry-a",
        queue_position: 1,
        replayed: false,
      })
      .mockResolvedValueOnce({
        status: "queued",
        delivery: "queued",
        idempotency_key: "key-b",
        message_id: "message-b",
        queue_entry_id: "entry-b",
        queue_position: 1,
        replayed: false,
      });

    const data = payload({
      components: [
        { id: "root", component: "Column", children: ["button"] },
        {
          id: "button",
          component: "Button",
          child: "label",
          action: { event: { name: "confirm", context: {} } },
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
    // Action A queues and its cancellation starts.
    fireEvent.click(screen.getByRole("button", { name: "Confirm" }));
    await waitFor(() => expect(screen.getByText(/queued/)).toBeInTheDocument());
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(cancelQueuedSessionPrompt).toHaveBeenCalled());

    // Action B queues while A's cancellation is still in flight.
    fireEvent.click(screen.getByRole("button", { name: "Confirm" }));
    await waitFor(() => expect(submitSurfaceAction).toHaveBeenCalledTimes(2));

    // A's cancellation fails after B already owns the store. The failure
    // belongs to A's queue entry, so it must not replace B's queued state.
    await act(async () => releaseCancel?.());
    await waitFor(() => expect(screen.getByText(/queued/)).toBeInTheDocument());
    // B is still queued, so its cancel control stays available.
    expect(screen.getByRole("button", { name: "Cancel" })).toBeInTheDocument();
    expect(screen.queryByText("Action not queued")).toBeNull();
  });
});
