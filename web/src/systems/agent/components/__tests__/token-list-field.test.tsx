import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { TokenListField } from "../token-list-field";

describe("TokenListField", () => {
  it("Should add, dedupe, and remove tokens", async () => {
    const onChange = vi.fn();
    const { rerender } = render(
      <TokenListField
        description="Tools"
        label="Tools"
        onChange={onChange}
        placeholder="Add tool"
        testId="agent-create-tools"
        values={["compozy__skill_view"]}
      />
    );

    const user = userEvent.setup();
    const input = screen.getByTestId("agent-create-tools-input");
    await user.type(input, "mcp__github__*{enter}");
    expect(onChange).toHaveBeenCalledWith(["compozy__skill_view", "mcp__github__*"]);

    onChange.mockClear();
    rerender(
      <TokenListField
        description="Tools"
        label="Tools"
        onChange={onChange}
        placeholder="Add tool"
        testId="agent-create-tools"
        values={["compozy__skill_view", "mcp__github__*"]}
      />
    );
    await user.type(input, "compozy__skill_view{enter}");
    expect(onChange).toHaveBeenCalledWith(["compozy__skill_view", "mcp__github__*"]);

    onChange.mockClear();
    await user.click(screen.getByLabelText("Remove mcp__github__*"));
    expect(onChange).toHaveBeenCalledWith(["compozy__skill_view"]);
  });

  it("Should keep the text of a composition in the field until its own Enter", () => {
    const onChange = vi.fn();
    render(
      <TokenListField
        description="Sources"
        label="Sources"
        onChange={onChange}
        placeholder="Add source"
        testId="sources"
        values={[]}
      />
    );
    const input = screen.getByTestId("sources-input");
    fireEvent.change(input, { target: { value: "報告" } });
    fireEvent.keyDown(input, { key: "Enter", isComposing: true });
    fireEvent.keyDown(input, { key: "Enter", keyCode: 229 });
    expect(onChange).not.toHaveBeenCalled();
    expect(input).toHaveValue("報告");
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onChange).toHaveBeenCalledWith(["報告"]);
  });
});
