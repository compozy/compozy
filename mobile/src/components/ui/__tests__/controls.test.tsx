// Invariant: a shared control reports its name, state, and value, and it is a button only when a
// press does something. It says a result or an error that appears.
// Owning layer: the shared mobile components.
import { fireEvent, render, screen } from "@testing-library/react-native";
import * as Clipboard from "expo-clipboard";
import Tag from "lucide-react-native/icons/tag";
import { AccessibilityInfo, Alert, type AlertButton } from "react-native";

import { Chip } from "../chip";
import { CodeBlock } from "../code-block";
import { Markdown } from "../markdown";
import { Notice } from "../notice";
import { ProgressBar } from "../progress-bar";
import { PropertyRow } from "../property-row";
import { SearchField } from "../search-field";
import { TextField } from "../text-field";

const noop = () => undefined;
const announce = jest.mocked(AccessibilityInfo.announceForAccessibility);
/** VoiceOver has no live regions, so the app says these texts itself. */
const announceNews = jest.mocked(AccessibilityInfo.announceForAccessibilityWithOptions);
const news = () => announceNews.mock.calls.map(([text]) => text);

beforeEach(() => {
  announce.mockClear();
  announceNews.mockClear();
});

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
    expect(announce).toHaveBeenCalledWith("Code copied");
  });

  it("Should show and say that the system refused a copy", async () => {
    jest.mocked(Clipboard.setStringAsync).mockResolvedValueOnce(false);
    await render(<CodeBlock code="make gate" />);
    await fireEvent.press(screen.getByRole("button", { name: "Copy code" }));
    expect(await screen.findByRole("button", { name: "Couldn't copy the code" })).toBeTruthy();
    expect(announce).toHaveBeenCalledWith("Couldn't copy the code");
  });

  it("Should show the address of a link after a long press and copy it", async () => {
    const alert = jest.spyOn(Alert, "alert").mockImplementation(noop);
    await render(<Markdown>{"Read the [docs](https://compozy.com/docs)."}</Markdown>);
    await fireEvent(screen.getByRole("link", { name: "docs" }), "longPress");

    const [, address, buttons] = alert.mock.calls[0]! as [string, string, AlertButton[]];
    alert.mockRestore();
    expect(address).toBe("https://compozy.com/docs");
    buttons.find(button => button.text === "Copy link")!.onPress!();
    expect(Clipboard.setStringAsync).toHaveBeenCalledWith("https://compozy.com/docs");
  });

  it("Should say an error of a field when it appears and when it changes", async () => {
    const field = (error?: string) => <TextField label="Name" hint="Up to 80" error={error} />;
    await render(field());
    expect(news()).toEqual([]);

    await screen.rerender(field("Enter a name."));
    await screen.rerender(field("Enter a name."));
    await screen.rerender(field("Use a shorter name."));
    await screen.rerender(field());
    await screen.rerender(field("Use a shorter name."));
    expect(news()).toEqual(["Enter a name.", "Use a shorter name.", "Use a shorter name."]);
  });

  it("Should say a notice with its detail, unless the text is a part of the screen", async () => {
    await render(
      <>
        <Notice text="Couldn't save." detail="The disk is full." />
        <Notice live={false} text="Answer on the computer." />
      </>
    );
    expect(news()).toEqual(["Couldn't save. The disk is full."]);
  });
});
