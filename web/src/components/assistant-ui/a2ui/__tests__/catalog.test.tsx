import { UIProvider } from "@compozy/ui";
import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import type { SurfaceComponent } from "@/systems/session/lib/surface-payload";
import { a2uiCatalog } from "@/generated/a2ui-catalog";
import { OfficialSurface } from "../official-surface";
import { officialCatalog } from "../official-catalog";

const text = { id: "label", component: "Text", text: "Child" };
const cases: Array<{
  name: string;
  root: SurfaceComponent;
  children?: SurfaceComponent[];
  expected: string;
}> = [
  {
    name: "Row",
    root: { id: "root", component: "Row", children: ["label"] },
    children: [text],
    expected: "Child",
  },
  {
    name: "Column",
    root: { id: "root", component: "Column", children: ["label"] },
    children: [text],
    expected: "Child",
  },
  {
    name: "List",
    root: { id: "root", component: "List", children: ["label"] },
    children: [text],
    expected: "Child",
  },
  {
    name: "Card",
    root: { id: "root", component: "Card", child: "label" },
    children: [text],
    expected: "Child",
  },
  { name: "Divider", root: { id: "root", component: "Divider" }, expected: "separator" },
  { name: "Pill", root: { id: "root", component: "Pill", label: "Ready" }, expected: "Ready" },
  {
    name: "ChoicePicker",
    root: {
      id: "root",
      component: "ChoicePicker",
      options: [{ label: "Option", value: "a" }],
      value: ["a"],
    },
    expected: "Option",
  },
  {
    name: "Slider",
    root: { id: "root", component: "Slider", label: "Volume", value: 3 },
    expected: "Volume",
  },
  {
    name: "Table",
    root: {
      id: "root",
      component: "Table",
      columns: [{ key: "name", label: "Name" }],
      rows: [{ cells: ["Ana"] }],
    },
    expected: "Ana",
  },
  {
    name: "Chart",
    root: {
      id: "root",
      component: "Chart",
      kind: "line",
      series: [{ name: "Revenue", values: [1, 2] }],
      valueLabel: "Revenue chart",
    },
    expected: "Revenue chart",
  },
  {
    name: "ProgressBar",
    root: { id: "root", component: "ProgressBar", value: 0.5, label: "Progress" },
    expected: "Progress",
  },
];

describe("Official session catalog", () => {
  it("implements every generated catalog component", () => {
    expect([...officialCatalog.components.keys()].sort()).toEqual(
      Object.keys(a2uiCatalog.components).sort()
    );
  });

  it("does not render a foreign catalog or its raw content", () => {
    render(
      <UIProvider>
        <OfficialSurface
          data={{
            surface_id: "sample",
            revision: 1,
            catalog_id: "other",
            components: [{ id: "root", component: "Text", text: "private" }],
          }}
          disabled={false}
          onAction={() => {}}
        />
      </UIProvider>
    );
    expect(screen.getByText("Unsupported surface sample")).toBeInTheDocument();
    expect(screen.queryByText("private")).toBeNull();
  });

  it("does not render unknown components or their raw properties", () => {
    render(
      <UIProvider>
        <OfficialSurface
          data={{
            surface_id: "sample",
            revision: 1,
            catalog_id: "compozy/ui/v1",
            components: [
              { id: "root", component: "Iframe", src: "https://example.invalid/private" },
            ],
          }}
          disabled={false}
          onAction={() => {}}
        />
      </UIProvider>
    );
    expect(screen.getByText("Unsupported surface sample")).toBeInTheDocument();
    expect(screen.queryByText(/example.invalid/)).toBeNull();
  });

  it.each(cases)("renders $name", ({ root, children, expected }) => {
    render(
      <UIProvider>
        <OfficialSurface
          data={{
            surface_id: "sample",
            revision: 1,
            catalog_id: "compozy/ui/v1",
            components: [root, ...(children ?? [])],
            data_model: {},
          }}
          disabled={false}
          onAction={() => {}}
        />
      </UIProvider>
    );
    expect(screen.queryByText(/Unsupported surface/)).toBeNull();
    if (expected === "separator") expect(screen.getByRole("separator")).toBeInTheDocument();
    else if (expected === "Revenue chart")
      expect(screen.getByRole("img", { name: "Revenue chart: Revenue" })).toBeInTheDocument();
    else expect(screen.getAllByText(expected).length).toBeGreaterThan(0);
  });
});
