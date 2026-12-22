// Invariant: a shared control reports its name, state, and value, and it is a button only when a
// press does something. Owning layer: the shared mobile components.
import { fireEvent, render, screen } from "@testing-library/react-native";
import * as Clipboard from "expo-clipboard";
import Tag from "lucide-react-native/icons/tag";

import { Chip } from "../chip";
import { CodeBlock } from "../code-block";
import { ProgressBar } from "../progress-bar";
import { PropertyRow } from "../property-row";
import { SearchField } from "../search-field";

const noop = () => undefined;

describe("Shared controls", () => {
  it("Should offer a button only for a chip and a property that open something", async () => {
    await render(
      <>
        <Chip label="Working" />
        <PropertyRow icon={Tag} label="Project" value="platform" />
      </>
    );
    expect(screen.queryByRole("button")).toBeNull();

    await screen.rerender(
      <>
        <Chip label="Working" selected onPress={noop} />
        <PropertyRow icon={Tag} label="Project" value="platform" onPress={noop} />
      </>
    );
    expect(screen.getByRole("button", { name: "Working" })).toBeSelected();
    expect(screen.getByRole("button", { name: "Project, platform" })).toBeTruthy();
  });

  it("Should show the clear button only while the search has text", async () => {
    const onClear = jest.fn();
    const field = (value: string) => (
      <SearchField
        value={value}
        placeholder="Search sessions"
        onChangeText={noop}
        onClear={onClear}
      />
    );
    await render(field(""));
    expect(screen.queryByRole("button", { name: "Clear search" })).toBeNull();

    await screen.rerender(field("refund"));
    await fireEvent.press(screen.getByRole("button", { name: "Clear search" }));
    expect(onClear).toHaveBeenCalledTimes(1);
  });

  it("Should keep a progress value inside the bar", async () => {
    await render(<ProgressBar value={1.4} label="Context window" />);
    const bar = screen.getByLabelText("Context window");
    expect(bar).toHaveAccessibilityValue({ min: 0, max: 100, now: 100 });

    await screen.rerender(<ProgressBar value={Number.NaN} label="Context window" />);
    expect(screen.getByLabelText("Context window")).toHaveAccessibilityValue({ now: 0 });
  });

  it.each(["sh", undefined])("Should copy a block with language %p", async language => {
    await render(<CodeBlock language={language} code={"make gate\n"} />);
    await fireEvent.press(screen.getByRole("button", { name: "Copy code" }));
    expect(Clipboard.setStringAsync).toHaveBeenCalledWith("make gate");
    expect(await screen.findByRole("button", { name: "Copied" })).toBeTruthy();
  });
});
