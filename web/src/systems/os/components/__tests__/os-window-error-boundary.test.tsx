// Suite: shell error boundaries
// Invariant: a window or an overlay that fails leaves the rest of the shell in place. When its code
// did not load, the way out reloads the page, because React cannot load that code again. An overlay
// mounts with its host once its code is loaded. A closed failure requests nothing, and it is gone at
// the next open.
// Owning layer: OS shell components. No prior suite owned these boundaries.
import { fireEvent, render, screen, within } from "@testing-library/react";
import { useState, type ComponentType } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createDeferred } from "@/test/event-recorder";
import { deferComponent, type DeferredComponent } from "@/lib/defer-component";

import { DesktopCommandPaletteHost } from "../desktop-shell-overlays";
import { OsWindowErrorBoundary } from "../os-window-error-boundary";
import { ShellOverlayBoundary } from "../shell-overlay-boundary";

const paletteReady = createDeferred<void>();
vi.mock("../os-command-palette", async () => {
  await paletteReady.promise;
  return {
    OsCommandPalette: ({ initialQuery }: { initialQuery: string }) => (
      <output>{initialQuery}</output>
    ),
  };
});

const chunkError = () =>
  new TypeError("Failed to fetch dynamically imported module: http://localhost/assets/about.js");

const originalLocation = window.location;
let reload: ReturnType<typeof vi.fn>;

beforeEach(() => {
  reload = vi.fn();
  Object.defineProperty(window, "location", {
    configurable: true,
    value: { ...originalLocation, reload },
  });
  // React reports each contained failure.
  vi.spyOn(console, "error").mockImplementation(() => undefined);
});

afterEach(() => {
  Object.defineProperty(window, "location", { configurable: true, value: originalLocation });
  vi.restoreAllMocks();
});

describe("OsWindowErrorBoundary", () => {
  function renderWindow(error: Error) {
    const content: { error: Error | null } = { error };
    function WindowContent() {
      if (content.error) throw content.error;
      return <p>Session list</p>;
    }
    render(
      <OsWindowErrorBoundary title="Sessions">
        <WindowContent />
      </OsWindowErrorBoundary>
    );
    return content;
  }

  it("Should render the window again after a render failure", () => {
    const content = renderWindow(new Error("render failed"));
    content.error = null;

    fireEvent.click(screen.getByRole("button", { name: "Retry" }));

    expect(screen.getByText("Session list")).toBeInTheDocument();
    expect(reload).not.toHaveBeenCalled();
  });

  it("Should reload the page when the code of the window did not load", () => {
    renderWindow(chunkError());

    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Reload" }));

    expect(reload).toHaveBeenCalledOnce();
  });
});

describe("ShellOverlayBoundary", () => {
  it("Should hold the first palette keys away from the draft while the chunk loads", async () => {
    const draft = vi.fn();
    const dispatch = {
      run: vi.fn(),
      runById: vi.fn(),
      executeClientOp: vi.fn(),
      setPinned: vi.fn(),
    };
    render(
      <>
        <input aria-label="Draft" onKeyDown={draft} />
        <DesktopCommandPaletteHost open onOpenChange={vi.fn()} dispatch={dispatch} />
      </>
    );
    const input = screen.getByLabelText("Draft");
    input.focus();
    for (const key of ["l", "e", "Backspace", "o"]) {
      expect(fireEvent.keyDown(input, { key })).toBe(false);
    }
    expect(draft).not.toHaveBeenCalled();
    paletteReady.resolve();
    expect(await screen.findByText("lo")).toBeInTheDocument();
  });

  interface AboutProps {
    open: boolean;
  }
  function About({ open }: AboutProps) {
    return open ? <p>About CompozyOS</p> : null;
  }

  /** A shell that keeps its overlay mounted between opens. */
  function Shell({ Overlay }: { Overlay: DeferredComponent<AboutProps> }) {
    const [open, setOpen] = useState(true);
    return (
      <>
        <p>Conversation</p>
        <button onClick={() => setOpen(true)} type="button">
          Open About
        </button>
        <ShellOverlayBoundary onClose={() => setOpen(false)} open={open}>
          <Overlay open={open} />
        </ShellOverlayBoundary>
      </>
    );
  }

  it("Should keep the shell when an overlay does not load, and load it at the next open", async () => {
    const importAbout = vi
      .fn<() => Promise<ComponentType<AboutProps>>>()
      .mockRejectedValueOnce(chunkError())
      .mockResolvedValue(About);
    render(<Shell Overlay={deferComponent(importAbout)} />);

    const recovery = await screen.findByRole("dialog", { name: "This dialog couldn't open" });
    expect(screen.getByText("Conversation")).toBeInTheDocument();
    fireEvent.click(within(recovery).getByRole("button", { name: "Reload" }));
    expect(reload).toHaveBeenCalledOnce();

    fireEvent.click(within(recovery).getByRole("button", { name: "Close" }));
    expect(importAbout).toHaveBeenCalledOnce();
    fireEvent.click(await screen.findByRole("button", { name: "Open About" }));
    expect(await screen.findByText("About CompozyOS")).toBeInTheDocument();
  });

  it("Should mount an overlay with its host once its code is loaded", async () => {
    const Overlay = deferComponent(async () => About);
    await Overlay.load();

    render(<Shell Overlay={Overlay} />);

    expect(screen.getByText("About CompozyOS")).toBeInTheDocument();
  });
});
