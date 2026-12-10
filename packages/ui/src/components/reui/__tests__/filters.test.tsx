import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { Button, Filters, FiltersWithSearch, type FilterFieldsConfig } from "@compozy/ui";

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
  it("Should open a field's own picker when it lists no options", async () => {
    const user = userEvent.setup();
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
    await user.click(await screen.findByRole("option", { name: "Model" }));
    await user.click(await screen.findByRole("button", { name: "Pick GPT" }));

    expect(onChange).toHaveBeenCalledWith([
      expect.objectContaining({ field: "model", values: ["codex/gpt"] }),
    ]);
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
