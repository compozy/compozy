import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act as localeAct } from "@testing-library/react";
import { LoopEditorPalette } from "../editor/loop-editor-palette";
import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { LOOP_PALETTE } from "../../lib/loop-palette";
import { LoopEditorConnectionPicker } from "../editor/loop-editor-connection-picker";
import { LoopEditorPaletteMenu } from "../editor/loop-editor-palette-menu";
import { LoopEditorQuickAdd } from "../editor/loop-editor-quick-add";

describe("LoopEditorPaletteMenu", () => {
  it("Should render palette items and fire onAddNode", async () => {
    const user = userEvent.setup();
    const onAddNode = vi.fn();
    render(<LoopEditorPaletteMenu onAddNode={onAddNode} />);
    const trigger = screen.getByTestId("loop-editor-add-node");
    fireEvent.pointerDown(trigger, { button: 0, pointerType: "mouse" });
    await user.click(trigger);
    const item = await screen.findByTestId("loop-palette-menu-item-run-agent");
    expect(item).toHaveTextContent("Run agent");
    await user.click(item);
    expect(onAddNode).toHaveBeenCalledTimes(1);
    expect(onAddNode.mock.calls[0]?.[0]).toBe(LOOP_PALETTE()[0]?.items[0]);
  });

  it("Should disable the trigger when the editor is read-only", () => {
    render(<LoopEditorPaletteMenu disabled onAddNode={vi.fn()} />);
    expect(screen.getByTestId("loop-editor-add-node")).toBeDisabled();
  });
});

describe("LoopEditorQuickAdd", () => {
  it("Should show a search without a match as it was typed", async () => {
    render(
      <LoopEditorQuickAdd
        nodes={[]}
        onAddNode={vi.fn()}
        onOpenChange={vi.fn()}
        onRevealNode={vi.fn()}
        open
      />
    );
    fireEvent.change(await screen.findByTestId("loop-quick-add-input"), {
      target: { value: "Gestão" },
    });
    expect(screen.getByTestId("loop-quick-add-empty")).toHaveTextContent(
      "No kinds or nodes match “Gestão”."
    );
  });
});

describe("Loop node pickers with an input method", () => {
  it.each([
    {
      name: "quick add",
      renderPicker: (onOpenChange: (open: boolean) => void) => (
        <LoopEditorQuickAdd
          nodes={[]}
          onAddNode={vi.fn()}
          onOpenChange={onOpenChange}
          onRevealNode={vi.fn()}
          open
        />
      ),
    },
    {
      name: "connection picker",
      renderPicker: (onOpenChange: (open: boolean) => void) => (
        <LoopEditorConnectionPicker
          onOpenChange={onOpenChange}
          onPick={vi.fn()}
          open
          point={{ x: 0, y: 0 }}
          sourceNodeId="draft"
        />
      ),
    },
  ])("Should keep the $name open on the Escape that ends a word", async ({ renderPicker }) => {
    const onOpenChange = vi.fn();
    render(renderPicker(onOpenChange));
    const search = await screen.findByRole("combobox");
    fireEvent.keyDown(search, { key: "Escape", isComposing: true, keyCode: 229 });
    expect(onOpenChange).not.toHaveBeenCalled();
    fireEvent.keyDown(search, { key: "Escape" });
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });
});

it("Should keep the search query and insert a canonical node after a locale switch", () => {
  const previous = getLocalePreference();
  try {
    const onAddNode = vi.fn();
    render(<LoopEditorPalette onAddNode={onAddNode} />);
    const search = screen.getByLabelText("Filter node kinds");
    fireEvent.change(search, { target: { value: "run-agent" } });
    localeAct(() => {
      setLocalePreference("pt-BR");
    });
    expect(screen.getByLabelText("Filtrar tipos de nó")).toHaveValue("run-agent");
    expect(screen.getByTestId("loop-palette-item-run-agent")).toHaveTextContent("Executar agente");
    fireEvent.change(search, { target: { value: "Executar agente" } });
    fireEvent.keyDown(search, { key: "Enter" });
    expect(onAddNode.mock.calls[0]?.[0].buildRaw("node_id")).toMatchObject({
      id: "node_id",
      class: "action",
      kind: "run-agent",
    });
  } finally {
    localeAct(() => {
      setLocalePreference(previous);
    });
  }
});
