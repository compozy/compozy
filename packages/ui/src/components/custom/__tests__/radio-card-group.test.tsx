import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it } from "vitest";

import { RadioCardGroup, type RadioCardGroupOption } from "../radio-card-group";

type Level = "ask" | "read" | "edit" | "all";

const OPTIONS: RadioCardGroupOption<Level>[] = [
  { value: "ask", title: "Ask first" },
  { value: "read", title: "Allow reading" },
  { value: "edit", title: "Edit", disabled: true },
  { value: "all", title: "Allow everything" },
];

function Harness({ initial = "ask" as Level | null, disabled = false, readOnly = false }) {
  const [value, setValue] = useState<Level | null>(initial);
  return (
    <RadioCardGroup
      aria-label="Level"
      disabled={disabled}
      onValueChange={setValue}
      options={OPTIONS}
      readOnly={readOnly}
      value={value}
    />
  );
}

describe("RadioCardGroup", () => {
  it("Should keep one tab stop on the selected card", () => {
    render(<Harness initial="read" />);
    const tabbable = screen.getAllByRole("radio").filter(radio => radio.tabIndex === 0);
    expect(tabbable).toHaveLength(1);
    expect(tabbable[0]).toHaveAccessibleName("Allow reading");
  });

  it("Should give the first enabled card the tab stop when nothing is chosen", () => {
    render(<Harness initial={null} />);
    expect(screen.getByRole("radio", { name: "Ask first" })).toHaveAttribute("tabindex", "0");
  });

  it("Should move and select with arrows, skipping disabled cards and wrapping", () => {
    render(<Harness />);
    const ask = screen.getByRole("radio", { name: "Ask first" });
    fireEvent.keyDown(ask, { key: "ArrowDown" });
    const read = screen.getByRole("radio", { name: "Allow reading" });
    expect(read).toHaveAttribute("aria-checked", "true");
    expect(read).toHaveFocus();
    fireEvent.keyDown(read, { key: "ArrowRight" });
    const all = screen.getByRole("radio", { name: "Allow everything" });
    expect(all).toHaveAttribute("aria-checked", "true");
    fireEvent.keyDown(all, { key: "ArrowDown" });
    expect(screen.getByRole("radio", { name: "Ask first" })).toHaveAttribute(
      "aria-checked",
      "true"
    );
    fireEvent.keyDown(screen.getByRole("radio", { name: "Ask first" }), { key: "ArrowUp" });
    expect(all).toHaveAttribute("aria-checked", "true");
  });

  it("Should jump to the ends with Home and End", () => {
    render(<Harness initial="read" />);
    fireEvent.keyDown(screen.getByRole("radio", { name: "Allow reading" }), { key: "End" });
    expect(screen.getByRole("radio", { name: "Allow everything" })).toHaveFocus();
    fireEvent.keyDown(screen.getByRole("radio", { name: "Allow everything" }), { key: "Home" });
    expect(screen.getByRole("radio", { name: "Ask first" })).toHaveAttribute(
      "aria-checked",
      "true"
    );
  });

  it("Should leave a modified arrow to the shortcuts of the host", () => {
    render(<Harness />);
    const ask = screen.getByRole("radio", { name: "Ask first" });
    ask.focus();
    const chord = { key: "ArrowLeft", ctrlKey: true, altKey: true };
    expect(fireEvent.keyDown(ask, chord)).toBe(true);
    expect(ask).toHaveAttribute("aria-checked", "true");
    expect(ask).toHaveFocus();
  });

  it("Should let the keys read a read-only group and keep its choice", () => {
    render(<Harness initial="read" readOnly />);
    const read = screen.getByRole("radio", { name: "Allow reading" });
    const all = screen.getByRole("radio", { name: "Allow everything" });
    expect(all).toHaveAttribute("aria-disabled", "true");
    read.focus();
    fireEvent.keyDown(read, { key: "ArrowDown" });
    expect(all).toHaveFocus();
    fireEvent.keyDown(all, { key: "Enter" });
    fireEvent.click(all);
    expect(all).toHaveAttribute("aria-checked", "false");
    expect(read).toHaveAttribute("aria-checked", "true");
  });

  it("Should name and describe a card with the text of its option", () => {
    render(
      <>
        <RadioCardGroup
          aria-label="Level"
          onValueChange={() => undefined}
          options={[
            {
              value: "ask",
              title: "Ask first Default",
              "aria-label": "Ask first",
              "aria-describedby": "level-note",
            },
          ]}
          value="ask"
        />
        <p id="level-note">A change clears the saved rules.</p>
      </>
    );
    const card = screen.getByRole("radio", { name: "Ask first" });
    expect(card).toHaveAccessibleDescription("A change clears the saved rules.");
  });

  it("Should disable every card when the group is disabled", () => {
    render(<Harness disabled />);
    for (const radio of screen.getAllByRole("radio")) expect(radio).toBeDisabled();
  });
});
