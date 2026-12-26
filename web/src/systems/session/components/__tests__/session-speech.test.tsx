import { fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { SessionSpeechAction, SessionSpeechControls, SessionSpeechScope } from "../session-speech";
import { sessionSpeech } from "../../lib/session-speech-coordinator";

function installSpeech(localService: boolean) {
  class Utterance {
    onstart: (() => void) | null = null;
    onend: (() => void) | null = null;
    onerror: (() => void) | null = null;
    constructor(readonly text: string) {}
  }
  const synth = Object.assign(new EventTarget(), {
    getVoices: () => [{ voiceURI: "test", name: "Test voice", lang: "en-US", localService }],
    speak: vi.fn((utterance: Utterance) => utterance.onstart?.()),
    pause: vi.fn(),
    resume: vi.fn(),
    cancel: vi.fn(),
  });
  vi.stubGlobal("SpeechSynthesisUtterance", Utterance);
  vi.stubGlobal("speechSynthesis", synth);
  return synth;
}

function Pane({
  showRow = true,
  sessionId = "session",
  content = "Hello.",
}: {
  showRow?: boolean;
  sessionId?: string;
  content?: string;
}) {
  return (
    <SessionSpeechScope sessionId={sessionId} workspaceId="workspace">
      {showRow ? (
        <SessionSpeechAction messageId="message" content={[{ type: "text", text: content }]} />
      ) : null}
      <SessionSpeechControls />
    </SessionSpeechScope>
  );
}

afterEach(() => {
  sessionSpeech.dispose();
  vi.unstubAllGlobals();
});

describe("session read aloud surface", () => {
  it("keeps controls after row removal and stops when the owning session changes", () => {
    const synth = installSpeech(true);
    const view = render(<Pane />);
    fireEvent.click(screen.getByTestId("assistant-message-read-aloud"));
    expect(synth.speak).toHaveBeenCalledOnce();
    expect(sessionSpeech.store.getSnapshot().context.phase).toBe("playing");

    view.rerender(<Pane showRow={false} />);
    expect(synth.cancel).not.toHaveBeenCalled();
    expect(screen.queryByTestId("assistant-message-read-aloud")).not.toBeInTheDocument();
    const controls = screen.getByTestId("session-speech-controls");
    fireEvent.click(within(controls).getByRole("button", { name: "Pause reading" }));
    expect(synth.pause).toHaveBeenCalledOnce();
    fireEvent.click(within(controls).getByRole("button", { name: "Resume reading" }));
    expect(synth.resume).toHaveBeenCalledOnce();

    view.rerender(<Pane showRow={false} sessionId="other" />);
    expect(synth.cancel).toHaveBeenCalledOnce();
    expect(screen.queryByTestId("session-speech-controls")).not.toBeInTheDocument();
  });

  it("offers no action for code-only content and disables speech when only remote voices exist", () => {
    const synth = installSpeech(false);
    const view = render(<Pane content="```sh\nls\n```" />);
    expect(screen.queryByTestId("assistant-message-read-aloud")).not.toBeInTheDocument();
    view.rerender(<Pane />);
    expect(screen.getByTestId("assistant-message-read-aloud")).toBeDisabled();
    expect(synth.speak).not.toHaveBeenCalled();
  });
});
