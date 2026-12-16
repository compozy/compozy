import { Catalog, MessageProcessor } from "@a2ui/web_core";
import { A2uiSurface } from "@a2ui/react";
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { UIProvider } from "@compozy/ui";
import { officialTextField } from "../official-text-field";
import { officialText } from "../official-text";
import { officialCheckBox, officialSlider } from "../official-inputs";
import { officialChoicePicker } from "../official-choice-picker";
import { officialColumn } from "../official-layout";
import { officialButton } from "../official-button";

// This suite owns the official core's compatibility with our catalog boundary.
describe("A2UI official core", () => {
  it("renders bound markdown as text without links or HTML", () => {
    const catalog = new Catalog("compozy/ui/v1", "1.0", [officialText], []);
    const processor = new MessageProcessor([catalog]);
    processor.processMessages([
      { version: "1.0", createSurface: { surfaceId: "sample", catalogId: catalog.id } },
      {
        version: "1.0",
        updateComponents: {
          surfaceId: "sample",
          components: [{ id: "root", component: "Text", text: { "@path": "/text" } }],
        },
      },
      {
        version: "1.0",
        updateDataModel: {
          surfaceId: "sample",
          path: "/",
          value: {
            text: "**Hello** [link](https://example.com) <script>bad</script>",
          },
        },
      },
    ]);
    const surface = processor.model.surfacesMap.get("sample");
    if (!surface) throw new Error("Surface was not created");
    const view = render(<A2uiSurface surface={surface} />);
    expect(screen.getByText("Hello")).toBeInTheDocument();
    expect(view.container.querySelector("a, script")).toBeNull();
    view.unmount();
    processor.dispose();
  });

  it("renders a templated child for each bound list item", () => {
    const catalog = new Catalog("compozy/ui/v1", "1.0", [officialColumn, officialText], []);
    const processor = new MessageProcessor([catalog]);
    processor.processMessages([
      { version: "1.0", createSurface: { surfaceId: "sample", catalogId: catalog.id } },
      {
        version: "1.0",
        updateDataModel: {
          surfaceId: "sample",
          path: "/",
          value: { items: [{ name: "Ana" }, { name: "Bia" }] },
        },
      },
      {
        version: "1.0",
        updateComponents: {
          surfaceId: "sample",
          components: [
            { id: "root", component: "Column", children: { componentId: "item", path: "/items" } },
            { id: "item", component: "Text", text: { "@path": "name" } },
          ],
        },
      },
    ]);
    const surface = processor.model.surfacesMap.get("sample");
    if (!surface) throw new Error("Surface was not created");
    const view = render(<A2uiSurface surface={surface} />);
    expect(screen.getByText("Ana")).toBeInTheDocument();
    expect(screen.getByText("Bia")).toBeInTheDocument();
    view.unmount();
    processor.dispose();
  });

  it("dispatches an event with its resolved context", () => {
    const catalog = new Catalog("compozy/ui/v1", "1.0", [officialButton, officialText], []);
    const action = vi.fn();
    const processor = new MessageProcessor([catalog], action);
    processor.processMessages([
      { version: "1.0", createSurface: { surfaceId: "sample", catalogId: catalog.id } },
      { version: "1.0", updateDataModel: { surfaceId: "sample", path: "/", value: { party: 2 } } },
      {
        version: "1.0",
        updateComponents: {
          surfaceId: "sample",
          components: [
            {
              id: "root",
              component: "Button",
              child: "label",
              action: { event: { name: "confirm", context: { party: { "@path": "/party" } } } },
            },
            { id: "label", component: "Text", text: "Confirm" },
          ],
        },
      },
    ]);
    const surface = processor.model.surfacesMap.get("sample");
    if (!surface) throw new Error("Surface was not created");
    const view = render(
      <UIProvider>
        <A2uiSurface surface={surface} />
      </UIProvider>
    );
    fireEvent.click(screen.getByRole("button", { name: "Confirm" }));
    expect(action).toHaveBeenCalledWith(
      expect.objectContaining({ name: "confirm", sourceComponentId: "root", context: { party: 2 } })
    );
    view.unmount();
    processor.dispose();
  });

  it("writes checkbox changes to the bound data model", () => {
    const catalog = new Catalog("compozy/ui/v1", "1.0", [officialCheckBox], []);
    const processor = new MessageProcessor([catalog]);
    processor.processMessages([
      { version: "1.0", createSurface: { surfaceId: "sample", catalogId: catalog.id } },
      {
        version: "1.0",
        updateComponents: {
          surfaceId: "sample",
          components: [
            {
              id: "root",
              component: "CheckBox",
              label: "Confirm",
              value: { "@path": "/accepted" },
            },
          ],
        },
      },
      {
        version: "1.0",
        updateDataModel: { surfaceId: "sample", path: "/", value: { accepted: false } },
      },
    ]);
    const surface = processor.model.surfacesMap.get("sample");
    if (!surface) throw new Error("Surface was not created");
    const view = render(
      <UIProvider>
        <A2uiSurface surface={surface} />
      </UIProvider>
    );
    fireEvent.click(screen.getByRole("checkbox", { name: "Confirm" }));
    expect(surface.dataModel.get("/accepted")).toBe(true);
    view.unmount();
    processor.dispose();
  });

  it("renders a local error when a choice binding resolves to a non-array", () => {
    const catalog = new Catalog("compozy/ui/v1", "1.0", [officialChoicePicker], []);
    const processor = new MessageProcessor([catalog]);
    processor.processMessages([
      { version: "1.0", createSurface: { surfaceId: "sample", catalogId: catalog.id } },
      {
        version: "1.0",
        updateDataModel: { surfaceId: "sample", path: "/", value: { chosen: 7 } },
      },
      {
        version: "1.0",
        updateComponents: {
          surfaceId: "sample",
          components: [
            {
              id: "root",
              component: "ChoicePicker",
              label: "Pick",
              options: [{ label: "One", value: "one" }],
              value: { "@path": "/chosen" },
            },
          ],
        },
      },
    ]);
    const surface = processor.model.surfacesMap.get("sample");
    if (!surface) throw new Error("Surface was not created");
    const view = render(
      <UIProvider>
        <A2uiSurface surface={surface} />
      </UIProvider>
    );
    expect(screen.getByRole("alert")).toHaveTextContent(/invalid value/);
    view.unmount();
    processor.dispose();
  });

  it("keeps a slider continuous when steps is omitted", () => {
    const catalog = new Catalog("compozy/ui/v1", "1.0", [officialSlider], []);
    const processor = new MessageProcessor([catalog]);
    processor.processMessages([
      { version: "1.0", createSurface: { surfaceId: "sample", catalogId: catalog.id } },
      {
        version: "1.0",
        updateDataModel: { surfaceId: "sample", path: "/", value: { level: 0 } },
      },
      {
        version: "1.0",
        updateComponents: {
          surfaceId: "sample",
          components: [
            {
              id: "root",
              component: "Slider",
              label: "Level",
              min: 0,
              max: 1,
              value: { "@path": "/level" },
            },
          ],
        },
      },
    ]);
    const surface = processor.model.surfacesMap.get("sample");
    if (!surface) throw new Error("Surface was not created");
    const view = render(
      <UIProvider>
        <A2uiSurface surface={surface} />
      </UIProvider>
    );
    const slider = screen.getByLabelText("Level") as HTMLInputElement;
    expect(slider).toHaveAttribute("type", "range");
    // Without `steps` the range must be continuous, not rounded to whole units.
    expect(Number(slider.step)).toBeGreaterThan(0);
    expect(Number(slider.step)).toBeLessThan(0.01);
    // The slider writes its edit through the bound data model.
    fireEvent.change(slider, { target: { value: "0.25" } });
    const level = surface.dataModel.get("/level") as number;
    expect(level).toBeGreaterThan(0);
    expect(level).toBeLessThan(1);
    view.unmount();
    processor.dispose();
  });

  it("resolves a binding and writes an edit to the surface data model", () => {
    const catalog = new Catalog("compozy/ui/v1", "1.0", [officialTextField], []);
    const processor = new MessageProcessor([catalog]);
    processor.processMessages([
      { version: "1.0", createSurface: { surfaceId: "sample", catalogId: catalog.id } },
      {
        version: "1.0",
        updateComponents: {
          surfaceId: "sample",
          components: [
            {
              id: "root",
              component: "TextField",
              value: { "@path": "/name" },
              "@accessibility": { label: "Name" },
            },
          ],
        },
      },
      {
        version: "1.0",
        updateDataModel: { surfaceId: "sample", path: "/", value: { name: "Ana" } },
      },
    ]);
    const surface = processor.model.surfacesMap.get("sample");
    expect(surface).toBeDefined();
    if (!surface) throw new Error("Surface was not created");
    const view = render(
      <UIProvider>
        <A2uiSurface surface={surface} />
      </UIProvider>
    );
    const input = screen.getByRole("textbox", { name: "Name" });
    expect(input).toHaveValue("Ana");
    fireEvent.change(input, { target: { value: "Bia" } });
    expect(surface.dataModel.get("/name")).toBe("Bia");
    view.unmount();
    processor.dispose();
  });
});
