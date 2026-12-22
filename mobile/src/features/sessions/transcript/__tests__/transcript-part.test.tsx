import { render, screen, userEvent } from "@testing-library/react-native";
import * as Clipboard from "expo-clipboard";
import { useState } from "react";

import { agentMessage, fixtureTranscript, textPart, userMessage } from "@/data/fixture-transcripts";

import { transcriptRows } from "../transcript-model";
import { TranscriptPart, type TranscriptView } from "../transcript-part";

// Images draw with native views and gestures that Jest does not have. No message here has one.
jest.mock("../attachment-thumbnail", () => ({ AttachmentThumbnail: () => null }));

const ANSWER = "Read `import.go`:\n\n- **Two** files changed.";
const ROWS = transcriptRows(
  fixtureTranscript([
    userMessage("msg_1", "Which files changed?"),
    agentMessage("msg_2", [textPart(ANSWER)]),
  ]),
  false,
  "en"
);

function Parts(actions: Partial<TranscriptView>) {
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  const view: TranscriptView = {
    isOpen: key => open.has(key),
    toggle: key => setOpen(new Set([key])),
    session: null,
    loadAttachment: async () => ({ uri: "" }),
    forkDisabled: false,
    ...actions,
  };
  return ROWS.map(row => <TranscriptPart key={row.key} row={row} view={view} />);
}

beforeEach(() => jest.useFakeTimers());
afterEach(() => jest.useRealTimers());

describe("a row of a live turn", () => {
  it("draws again only when its data changes", async () => {
    const isOpen = jest.fn(() => false);
    const view: TranscriptView = {
      isOpen,
      toggle: jest.fn(),
      session: null,
      loadAttachment: async () => ({ uri: "" }),
      forkDisabled: false,
    };
    // Each token builds the rows of the turn again.
    const row = (text: string) => ({ kind: "text" as const, key: "msg_2:0", text });
    await render(<TranscriptPart row={row("One")} view={view} />);
    isOpen.mockClear();

    await screen.rerender(<TranscriptPart row={row("One")} view={view} />);
    expect(isOpen).not.toHaveBeenCalled();

    await screen.rerender(<TranscriptPart row={row("One two")} view={view} />);
    expect(screen.getByText("One two")).toBeOnTheScreen();
  });
});

describe("the actions of a message", () => {
  it("copies and quotes the text that the agent wrote, with its markdown", async () => {
    const user = userEvent.setup();
    const onQuote = jest.fn();
    await render(<Parts onQuote={onQuote} />);

    await user.press(screen.getByRole("button", { name: "Copy message" }));
    await user.press(screen.getByRole("button", { name: "Quote in your message" }));

    expect(Clipboard.setStringAsync).toHaveBeenCalledWith(ANSWER);
    expect(onQuote).toHaveBeenCalledWith(ANSWER);
  });

  it("forks from the message of the user, and not while a turn runs", async () => {
    const user = userEvent.setup();
    const onFork = jest.fn();
    await render(<Parts onFork={onFork} />);

    // An answer has no fork: a fork starts at a message of the user.
    expect(screen.queryByRole("button", { name: "Fork from here" })).toBeNull();
    await user.longPress(screen.getByLabelText("You: Which files changed?"));
    await user.press(screen.getByRole("button", { name: "Fork from here" }));
    expect(onFork).toHaveBeenCalledWith("msg_1");

    await screen.rerender(<Parts onFork={onFork} forkDisabled />);
    expect(screen.getByRole("button", { name: "Fork from here" })).toBeDisabled();
  });
});
