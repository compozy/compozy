import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { CommandEmpty, CommandItem, CommandList } from "../../command";
import {
  CommandSelect,
  CommandSelectChip,
  CommandSelectChipStrip,
  CommandSelectGroup,
  CommandSelectShell,
  CommandSelectTrigger,
} from "../command-select";
import { UIProvider } from "../ui-provider";

describe("CommandSelect", () => {
  it("Should render the canonical trigger shell", () => {
    render(
      <CommandSelect>
        <CommandSelectTrigger label="claude-sonnet" selected data-testid="command-select-trigger" />
      </CommandSelect>
    );

    const trigger = screen.getByTestId("command-select-trigger");
    expect(trigger).toHaveAttribute("data-slot", "command-select-trigger");
    expect(trigger).toHaveTextContent("claude-sonnet");
  });

  // Invariant: the accessible name of the trigger always has the value on it. A field name comes
  // before the value and never replaces it.
  it("Should name the trigger with its field and its value", () => {
    render(
      <>
        <CommandSelect>
          <CommandSelectTrigger fieldLabel="Environment" label="auth-refresh" selected />
        </CommandSelect>
        <span id="where-label">Where it works</span>
        <CommandSelect>
          <CommandSelectTrigger aria-labelledby="where-label" label="alpha" selected />
        </CommandSelect>
        <CommandSelect>
          <CommandSelectTrigger placeholder="Select model" />
        </CommandSelect>
      </>
    );

    const [environment, where, model] = screen.getAllByRole("button");
    expect(environment).toHaveAccessibleName("Environment auth-refresh");
    expect(where).toHaveAccessibleName("Where it works alpha");
    expect(model).toHaveAccessibleName("Select model");
  });

  it("Should render shell, group, and command items when opened", () => {
    render(
      <CommandSelect open>
        <CommandSelectTrigger label="Select model" />
        <CommandSelectShell inputPlaceholder="Filter models">
          <CommandList>
            <CommandEmpty>No models</CommandEmpty>
            <CommandSelectGroup heading="Models" data-testid="command-select-group">
              <CommandItem value="opus">Opus</CommandItem>
            </CommandSelectGroup>
          </CommandList>
        </CommandSelectShell>
      </CommandSelect>
    );

    expect(screen.getByTestId("command-select-group")).toHaveAttribute(
      "data-slot",
      "command-select-group"
    );
    expect(screen.getByPlaceholderText("Filter models")).toBeInTheDocument();
    expect(screen.getByText("Opus")).toBeInTheDocument();
  });

  // Invariant: opening the picker by pointer puts the caret in its search field,
  // so typing filters and arrow keys move through the list.
  it("Should focus the search field when a pointer opens it", async () => {
    const user = userEvent.setup();
    render(
      <UIProvider reducedMotion="never">
        <CommandSelect>
          <CommandSelectTrigger label="Select model" />
          <CommandSelectShell inputPlaceholder="Filter models">
            <CommandList>
              <CommandItem value="opus">Opus</CommandItem>
            </CommandList>
          </CommandSelectShell>
        </CommandSelect>
      </UIProvider>
    );
    await user.click(screen.getByRole("button", { name: /Select model/ }));
    await waitFor(() => expect(screen.getByPlaceholderText("Filter models")).toHaveFocus());
  });

  it("Should render removable chips for multi-select consumers", () => {
    const onRemove = vi.fn();
    render(
      <CommandSelectChipStrip>
        <CommandSelectChip onRemove={onRemove}>codex</CommandSelectChip>
      </CommandSelectChipStrip>
    );

    const chip = screen.getByRole("button", { name: /codex/i });
    expect(chip).toHaveAttribute("data-slot", "command-select-chip");
    fireEvent.click(chip);
    expect(onRemove).toHaveBeenCalledTimes(1);
  });
});
