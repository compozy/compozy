import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it, onTestFinished, vi } from "vitest";

import {
  Button,
  Filters,
  FiltersWithSearch,
  type Filter,
  type FilterFieldConfig,
  type FilterFieldsConfig,
} from "@compozy/ui";

const FIELDS: FilterFieldsConfig<boolean> = [
  {
    key: "has_work",
    label: "Has work",
    type: "toggle",
  },
];

describe("Filters public surface", () => {
  it("Should resolve Filters from @compozy/ui and render an accessible add-filter control", () => {
    const onChange = vi.fn();

    render(
      <Filters<boolean>
        allowMultiple={false}
        fields={FIELDS}
        filters={[]}
        onChange={onChange}
        size="sm"
        trigger={
          <Button size="sm" variant="ghost" aria-label="Add filter">
            Filter
          </Button>
        }
      />
    );

    expect(screen.getByRole("button", { name: "Add filter" })).toBeInTheDocument();
  });

  it("Should expose each custom comparison operator exactly once", async () => {
    const user = userEvent.setup();

    render(
      <Filters<string>
        allowMultiple={false}
        fields={[
          {
            key: "created_at",
            label: "Created at",
            type: "custom",
            customRenderer: () => <span>Value</span>,
          },
        ]}
        filters={[{ id: "created-at", field: "created_at", operator: "is", values: [] }]}
        onChange={vi.fn()}
      />
    );

    await user.click(screen.getByRole("button", { name: "is" }));
    await screen.findByRole("menuitem", { name: "before" });

    expect(screen.getAllByRole("menuitem").map(item => item.textContent)).toEqual([
      "is",
      "after",
      "before",
      "between",
      "is empty",
      "is not empty",
    ]);
  });

  // A field that draws its own picker (`optionsRenderer`) opens it without a static option list.
  // jsdom has no geometry for a submenu's hover guard: a pointer crossing from the trigger closes
  // the submenu on the way. The keyboard opens it, and the pointer check would only see the parent
  // menu's guard layer.
  it("Should open a field's own picker when it lists no options", async () => {
    const user = userEvent.setup({ pointerEventsCheck: 0 });
    const onChange = vi.fn();

    render(
      <Filters<string>
        allowMultiple={false}
        fields={[
          {
            key: "model",
            label: "Model",
            type: "multiselect",
            options: [],
            optionsRenderer: ({ onChange: pick }) => (
              <button type="button" onClick={() => pick(["codex/gpt"])}>
                Pick GPT
              </button>
            ),
          },
        ]}
        filters={[]}
        onChange={onChange}
        trigger={
          <Button size="sm" variant="ghost" aria-label="Add filter">
            Filter
          </Button>
        }
      />
    );

    await user.click(screen.getByRole("button", { name: "Add filter" }));
    const model = await screen.findByRole("option", { name: "Model" });
    act(() => model.focus());
    await user.keyboard("{ArrowRight}");
    await user.click(await screen.findByRole("button", { name: "Pick GPT" }));

    expect(onChange).toHaveBeenCalledWith([
      expect.objectContaining({ field: "model", values: ["codex/gpt"] }),
    ]);
  });

  // The searchable menu's keyboard opens a picker field too: Enter never adds it empty.
  it("Should open a field's own picker from the search field's keyboard", async () => {
    const user = userEvent.setup({ pointerEventsCheck: 0 });
    const onChange = vi.fn();
    render(<PickerFilters filters={[]} onChange={onChange} />);

    await openModelPicker(user);
    await user.click(await screen.findByRole("button", { name: "Pick GPT" }));

    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith([
      expect.objectContaining({ field: "model", values: ["codex/gpt"] }),
    ]);
  });

  // Without multiple chips the menu edits the field's one chip. An owner that rebuilds the chip
  // with its own stable id, and keeps only the first chip per field, still gets every pick.
  it("Should keep two picks in one open picker when the owner rebuilds the chip id", async () => {
    const user = userEvent.setup({ pointerEventsCheck: 0 });
    render(<StableChipOwner />);

    await openModelPicker(user);
    await user.click(await screen.findByRole("button", { name: "Pick GPT" }));
    await user.click(screen.getByRole("button", { name: "Pick Opus" }));

    expect(screen.getByTestId("model-values")).toHaveTextContent("codex/gpt,claude/opus");
  });

  // A pick gives the chip values, so `is empty` / `is not empty` yield to the field's default:
  // a chip that hides its values would make the pick invisible.
  it("Should replace a valueless operator when the menu picks a value", async () => {
    const user = userEvent.setup({ pointerEventsCheck: 0 });
    const onChange = vi.fn();
    render(
      <PickerFilters
        filters={[{ id: "chip-model", field: "model", operator: "empty", values: [] }]}
        onChange={onChange}
      />
    );

    await openModelPicker(user);
    await user.click(await screen.findByRole("button", { name: "Pick GPT" }));

    expect(onChange).toHaveBeenCalledWith([
      expect.objectContaining({ operator: "is_any_of", values: ["codex/gpt"] }),
    ]);
  });

  // A single-select field with its own picker takes the select default, as its option list does.
  it("Should give a custom select picker the select operator", async () => {
    const user = userEvent.setup({ pointerEventsCheck: 0 });
    const onChange = vi.fn();
    render(
      <PickerFilters
        fields={[{ ...PICKER_FIELD, type: "select" }]}
        filters={[]}
        onChange={onChange}
      />
    );

    await openModelPicker(user);
    await user.click(await screen.findByRole("button", { name: "Pick GPT" }));

    expect(onChange).toHaveBeenCalledWith([
      expect.objectContaining({ operator: "is", values: ["codex/gpt"] }),
    ]);
  });

  // With one chip per field, a multi-select stays in the menu only where its submenu edits that
  // chip. An empty one without a picker would add a second chip, so it leaves the menu.
  it("Should hide a used multi-select that cannot edit its chip from the menu", async () => {
    const user = userEvent.setup();
    render(
      <PickerFilters
        fields={[
          { key: "labels", label: "Labels", type: "multiselect", options: [] },
          PICKER_FIELD,
        ]}
        filters={[
          { id: "chip-labels", field: "labels", operator: "is_any_of", values: ["a"] },
          { id: "chip-model", field: "model", operator: "is_any_of", values: ["codex/gpt"] },
        ]}
        onChange={vi.fn()}
      />
    );

    await user.click(screen.getByRole("button", { name: "Add filter" }));

    expect(await screen.findByRole("option", { name: "Model" })).toBeInTheDocument();
    expect(screen.queryByRole("option", { name: "Labels" })).not.toBeInTheDocument();
  });

  it("Should find an accented field from text without accents", async () => {
    const user = userEvent.setup({ pointerEventsCheck: 0 });
    render(
      <PickerFilters
        fields={[{ ...PICKER_FIELD, key: "team", label: "Gestão" }, PICKER_FIELD]}
        filters={[]}
        onChange={vi.fn()}
      />
    );

    await user.click(screen.getByRole("button", { name: "Add filter" }));
    const search = await screen.findByPlaceholderText("Filter...");
    act(() => search.focus());
    await user.keyboard("gestao");

    expect(screen.getByRole("option", { name: "Gestão" })).toBeInTheDocument();
    expect(screen.queryByRole("option", { name: "Model" })).not.toBeInTheDocument();
  });

  // Safari reports the Enter that accepts a word with key code 229 only.
  it.each([{ isComposing: true }, { keyCode: 229 }])(
    "Should leave Enter to an open composition (%o)",
    async composition => {
      const user = userEvent.setup({ pointerEventsCheck: 0 });
      const onChange = vi.fn();
      render(
        <FiltersWithSearch<boolean>
          fields={FIELDS}
          filters={[]}
          onChange={onChange}
          trigger={
            <Button size="sm" variant="ghost" aria-label="Add filter">
              Filter
            </Button>
          }
        />
      );

      await user.click(screen.getByRole("button", { name: "Add filter" }));
      const search = await screen.findByPlaceholderText("Filter...");
      act(() => search.focus());
      fireEvent.keyDown(search, { key: "Enter", ...composition });
      expect(onChange).not.toHaveBeenCalled();

      fireEvent.keyDown(search, { key: "Enter" });
      expect(onChange).toHaveBeenCalledTimes(1);
    }
  );

  it("Should scroll to an option for the keyboard and stay still under the pointer", async () => {
    const user = userEvent.setup({ pointerEventsCheck: 0 });
    render(
      <Filters<string>
        fields={[
          {
            key: "status",
            label: "Status",
            type: "select",
            options: [
              { value: "open", label: "Open" },
              { value: "closed", label: "Closed" },
              { value: "merged", label: "Merged" },
            ],
          },
        ]}
        filters={[{ id: "status", field: "status", operator: "is", values: ["open"] }]}
        onChange={vi.fn()}
      />
    );
    await user.click(screen.getByRole("button", { name: "Open" }));
    const merged = await screen.findByRole("option", { name: "Merged" });
    const scroll = vi.spyOn(Element.prototype, "scrollIntoView");
    onTestFinished(() => scroll.mockRestore());

    await user.hover(merged);
    expect(merged).toHaveAttribute("aria-selected", "true");
    // The menu scrolls in the next frame.
    await act(
      () =>
        new Promise<void>(resolve => {
          requestAnimationFrame(() => resolve());
        })
    );
    expect(scroll).not.toHaveBeenCalled();

    act(() => screen.getByPlaceholderText("Search status...").focus());
    await user.keyboard("{ArrowUp}");
    await waitFor(() =>
      expect(scroll.mock.contexts).toEqual([screen.getByRole("option", { name: "Closed" })])
    );
  });

  it("Should resolve FiltersWithSearch from @compozy/ui as a distinct searchable variant", () => {
    const onChange = vi.fn();

    render(
      <FiltersWithSearch<boolean>
        allowMultiple={false}
        fields={FIELDS}
        filters={[]}
        onChange={onChange}
        size="sm"
        trigger={
          <Button size="sm" variant="ghost" aria-label="Add filter with search">
            Filter
          </Button>
        }
      />
    );

    expect(screen.getByRole("button", { name: "Add filter with search" })).toBeInTheDocument();
    expect(FiltersWithSearch).not.toBe(Filters);
  });
});

const PICKER_FIELD: FilterFieldConfig<string> = {
  key: "model",
  label: "Model",
  type: "multiselect",
  options: [],
  optionsRenderer: ({ values, onChange: pick }) => (
    <>
      <button type="button" onClick={() => pick([...values, "codex/gpt"])}>
        Pick GPT
      </button>
      <button type="button" onClick={() => pick([...values, "claude/opus"])}>
        Pick Opus
      </button>
    </>
  ),
};

function PickerFilters({
  fields = [PICKER_FIELD],
  filters,
  onChange,
}: {
  fields?: FilterFieldConfig<string>[];
  filters: Filter<string>[];
  onChange: (filters: Filter<string>[]) => void;
}) {
  return (
    <FiltersWithSearch<string>
      allowMultiple={false}
      fields={fields}
      filters={filters}
      onChange={onChange}
      showChips={false}
      trigger={
        <Button size="sm" variant="ghost" aria-label="Add filter">
          Filter
        </Button>
      }
    />
  );
}

/** Stores values, not chips, and rebuilds the field's chip with a stable id each render. */
function StableChipOwner() {
  const [values, setValues] = useState<string[]>([]);
  const filters: Filter<string>[] =
    values.length > 0 ? [{ id: "stable-model", field: "model", operator: "is", values }] : [];
  return (
    <>
      <PickerFilters
        filters={filters}
        onChange={next => setValues(next.find(chip => chip.field === "model")?.values ?? [])}
      />
      <span data-testid="model-values">{values.join(",")}</span>
    </>
  );
}

/** Opens the add-filter menu and the Model picker from the search field's keyboard. */
async function openModelPicker(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole("button", { name: "Add filter" }));
  const search = await screen.findByPlaceholderText("Filter...");
  act(() => search.focus());
  await user.keyboard("{ArrowDown}{Enter}");
}
