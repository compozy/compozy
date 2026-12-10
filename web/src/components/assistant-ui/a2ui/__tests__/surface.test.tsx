import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";
import { SessionSurfacePart } from "../session-surface-part";
import { SurfaceNode } from "../surface-node";
import { SurfaceMarkdown } from "../markdown";
import { readPointer, writePointer } from "../surface-data";
import type { SurfaceComponent, SurfacePayload } from "@/systems/session/lib/surface-payload";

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

describe("SurfaceNode", () => {
  it("Should render a Text inside a Column", () => {
    const components = new Map(ROOT_COLUMN.map(component => [component.id, component]));
    render(
      <UIProvider>
        <SurfaceNode
          ctx={{
            components,
            model: {},
            disabled: true,
            onModelChange: () => {},
            onAction: () => {},
          }}
          id="root"
        />
      </UIProvider>
    );
    expect(screen.getByText("2 pessoas, 19:00")).toBeInTheDocument();
  });

  it("Should render an Unsupported surface without raw props", () => {
    const components = new Map([
      ["root", { id: "root", component: "Iframe", src: "https://evil" }],
    ]);
    render(
      <SurfaceNode
        ctx={{ components, model: {}, disabled: true, onModelChange: () => {}, onAction: () => {} }}
        id="root"
      />
    );
    expect(screen.getByText("Unsupported surface")).toBeInTheDocument();
    expect(screen.queryByText(/https:\/\/evil/)).toBeNull();
  });

  it("Should resolve a data binding and keep edits local", () => {
    const onModelChange = vi.fn();
    const components = new Map<string, SurfaceComponent>([
      ["root", { id: "root", component: "TextField", label: "Nome", value: { "@path": "/nome" } }],
    ]);
    render(
      <UIProvider>
        <SurfaceNode
          ctx={{
            components,
            model: { nome: "Ana" },
            disabled: false,
            onModelChange,
            onAction: () => {},
          }}
          id="root"
        />
      </UIProvider>
    );
    const input = screen.getByLabelText("Nome") as HTMLInputElement;
    expect(input.value).toBe("Ana");
    fireEvent.change(input, { target: { value: "Bia" } });
    expect(onModelChange).toHaveBeenCalledWith({ nome: "Bia" });
  });
});

describe("SessionSurfacePart", () => {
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

describe("surface-data", () => {
  it("Should read and write JSON Pointers without mutating the source", () => {
    const model = { a: { b: 1 }, list: [10, 20] };
    expect(readPointer(model, "/a/b")).toBe(1);
    expect(readPointer(model, "/list/1")).toBe(20);
    const next = writePointer(model, "/a/b", 2);
    expect((next as { a: { b: number } }).a.b).toBe(2);
    expect((model as { a: { b: number } }).a.b).toBe(1);
  });
});
