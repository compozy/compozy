import { fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { SessionSpeechAction, SessionSpeechControls, SessionSpeechScope } from "../session-speech";
import { SpeechContext, SessionSpeechSourceContext } from "../../lib/session-speech-context";
import { useGuardInheritedSpeech } from "../../hooks/use-inherited-speech";
import {
  SessionTranscriptHasOlderContext,
  SessionTranscriptMessagesContext,
} from "../../lib/session-transcript-thread-context-value";
import { prepareSpeechMarkdown } from "../../lib/session-speech-text";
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
        <SessionSpeechAction messageId="message" prepared={prepareSpeechMarkdown([content])} />
      ) : null}
      <SessionSpeechControls />
    </SessionSpeechScope>
  );
}

function WindowedPane({ hasOlder, showRow }: { hasOlder: boolean; showRow: boolean }) {
  return (
    <SessionTranscriptHasOlderContext value={hasOlder}>
      <SessionTranscriptMessagesContext value={[]}>
        <Pane showRow={showRow} />
      </SessionTranscriptMessagesContext>
    </SessionTranscriptHasOlderContext>
  );
}

function CachedInheritedResponse({ available }: { available: boolean }) {
  const context = useGuardInheritedSpeech("source-session", available, ["inherited"]);
  return (
    <SpeechContext value={context}>
      <SessionSpeechSourceContext value="source-session">
        <SessionSpeechAction
          messageId="inherited"
          prepared={prepareSpeechMarkdown(["Inherited text."])}
        />
      </SessionSpeechSourceContext>
    </SpeechContext>
  );
}

function InheritedPane({ available }: { available: boolean }) {
  return (
    <SessionSpeechScope sessionId="session" workspaceId="workspace">
      <CachedInheritedResponse available={available} />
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

  it("continues when an older page leaves the cache, but stops when complete history proves absence", () => {
    const synth = installSpeech(true);
    const view = render(<WindowedPane hasOlder showRow />);
    fireEvent.click(screen.getByTestId("assistant-message-read-aloud"));
    view.rerender(<WindowedPane hasOlder showRow={false} />);
    expect(synth.cancel).not.toHaveBeenCalled();
    expect(screen.getByTestId("session-speech-controls")).toBeInTheDocument();
    view.rerender(<WindowedPane hasOlder={false} showRow={false} />);
    expect(synth.cancel).toHaveBeenCalledOnce();
    expect(screen.queryByTestId("session-speech-controls")).not.toBeInTheDocument();
  });

  it("revokes cached inherited speech without removing the displayed history", () => {
    const synth = installSpeech(true);
    const view = render(<InheritedPane available />);
    fireEvent.click(screen.getByTestId("assistant-message-read-aloud"));
    expect(sessionSpeech.store.getSnapshot().context.key?.sourceSessionId).toBe("source-session");
    view.rerender(<InheritedPane available={false} />);
    expect(synth.cancel).toHaveBeenCalledOnce();
    expect(screen.queryByTestId("assistant-message-read-aloud")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-speech-controls")).not.toBeInTheDocument();
  });

  it("offers no action for code-only content and disables speech when only remote voices exist", () => {
    const synth = installSpeech(false);
    const view = render(<Pane content={"```sh\nls\n```"} />);
    expect(screen.queryByTestId("assistant-message-read-aloud")).not.toBeInTheDocument();
    view.rerender(<Pane />);
    expect(screen.getByTestId("assistant-message-read-aloud")).toBeDisabled();
    expect(synth.speak).not.toHaveBeenCalled();
  });
});
