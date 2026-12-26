import { act, fireEvent, render as renderView, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactElement } from "react";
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
import { SessionApiError } from "../../adapters/session-api-errors";
import { sessionKeys } from "../../lib/query-keys";
import { SessionChatRuntimeProvider } from "../session-chat-runtime-provider";
import { primarySessionFixture } from "../../mocks/fixtures";
import { PROFILE_AGGREGATE } from "@/systems/profiles";

function render(
  ui: ReactElement,
  queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
) {
  const view = renderView(ui, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    ),
  });
  return { ...view, queryClient };
}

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

const TEST_INHERITED_SOURCE = {
  sourceSessionId: "source-session",
  inheritedPath: ["session", "intermediate"],
  inheritedWorkspaceId: "inherited-workspace",
};

interface CachedInheritedHistory {
  messages: readonly { id: string; metadata?: unknown }[];
  rangeExhausted: boolean;
}

const COMPLETE_INHERITED_HISTORY: CachedInheritedHistory = {
  messages: [{ id: "inherited" }],
  rangeExhausted: true,
};

function CachedInheritedResponse({
  available,
  history,
}: {
  available: boolean;
  history: CachedInheritedHistory;
}) {
  const context = useGuardInheritedSpeech(
    "source-session",
    available,
    history.messages,
    history.rangeExhausted
  );
  return (
    <SpeechContext value={context}>
      <SessionSpeechSourceContext value={TEST_INHERITED_SOURCE}>
        {history.messages.some(message => message.id === "inherited") ? (
          <SessionSpeechAction
            messageId="inherited"
            prepared={prepareSpeechMarkdown(["Inherited text."])}
          />
        ) : null}
      </SessionSpeechSourceContext>
    </SpeechContext>
  );
}

function InheritedPane({
  available,
  showRow = true,
  readOnly = false,
  history = COMPLETE_INHERITED_HISTORY,
}: {
  available: boolean;
  showRow?: boolean;
  readOnly?: boolean;
  history?: CachedInheritedHistory;
}) {
  return (
    <SessionSpeechScope sessionId="session" workspaceId="workspace" readOnly={readOnly}>
      {showRow ? <CachedInheritedResponse available={available} history={history} /> : null}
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

  it.each(["complete absence", "known failure"] as const)(
    "retains paused inherited speech when only the newest page reloads, then stops on %s",
    reason => {
      const synth = installSpeech(true);
      const view = render(<InheritedPane available />);
      fireEvent.click(screen.getByTestId("assistant-message-read-aloud"));
      fireEvent.click(
        within(screen.getByTestId("session-speech-controls")).getByRole("button", {
          name: "Pause reading",
        })
      );
      view.rerender(<InheritedPane available showRow={false} />);
      // The source remounts after an inactive query was evicted. Its newest page
      // does not include the older speaking row, but does not prove it was deleted.
      view.rerender(
        <InheritedPane
          available
          history={{
            messages: [{ id: "newest" }],
            rangeExhausted: false,
          }}
        />
      );
      expect(synth.cancel).not.toHaveBeenCalled();
      expect(sessionSpeech.store.getSnapshot().context.phase).toBe("paused");
      expect(screen.getByTestId("session-speech-controls")).toBeInTheDocument();
      expect(screen.queryByTestId("assistant-message-read-aloud")).not.toBeInTheDocument();
      view.rerender(
        <InheritedPane
          available
          history={
            reason === "complete absence"
              ? { messages: [{ id: "newest" }], rangeExhausted: true }
              : {
                  messages: [{ id: "inherited", metadata: { custom: { speechFailedTurn: true } } }],
                  rangeExhausted: false,
                }
          }
        />
      );
      expect(synth.cancel).toHaveBeenCalledOnce();
      expect(screen.queryByTestId("session-speech-controls")).not.toBeInTheDocument();
    }
  );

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

  it.each([
    {
      label: "transcript",
      queryKey: sessionKeys.inheritedTranscript("inherited-workspace", "session"),
    },
    {
      label: "predecessor detail",
      queryKey: sessionKeys.detail("inherited-workspace", "intermediate"),
    },
    { label: "owner transcript", queryKey: sessionKeys.transcript("workspace", "session") },
    { label: "owner detail", queryKey: sessionKeys.detail("workspace", "session") },
  ])(
    "keeps an offscreen inherited response playing until its $label read is denied",
    async ({ queryKey }) => {
      const synth = installSpeech(true);
      const view = render(<InheritedPane available />);
      fireEvent.click(screen.getByTestId("assistant-message-read-aloud"));
      expect(synth.speak).toHaveBeenCalledOnce();
      view.rerender(<InheritedPane available showRow={false} />);
      expect(synth.cancel).not.toHaveBeenCalled();
      expect(screen.queryByTestId("assistant-message-read-aloud")).not.toBeInTheDocument();
      expect(screen.getByTestId("session-speech-controls")).toBeInTheDocument();
      act(() => {
        view.queryClient.setQueryData(queryKey, {});
        view.queryClient.removeQueries({ queryKey, exact: true });
      });
      expect(synth.cancel).not.toHaveBeenCalled();

      const failRead = (key: readonly unknown[], status: number) =>
        act(async () => {
          await view.queryClient
            .fetchQuery({
              queryKey: key,
              queryFn: () => Promise.reject(new SessionApiError("Read failed", status)),
            })
            .catch(() => undefined);
        });
      await failRead(sessionKeys.detail("workspace", "unrelated"), 404);
      await failRead(queryKey, 503);
      expect(synth.cancel).not.toHaveBeenCalled();
      await failRead(queryKey, 404);
      expect(synth.cancel).toHaveBeenCalledOnce();
      expect(screen.queryByTestId("session-speech-controls")).not.toBeInTheDocument();
    }
  );

  it("retains the first authorization failure when the automatic retry fails transiently", async () => {
    const synth = installSpeech(true);
    const view = render(<InheritedPane available />);
    fireEvent.click(screen.getByTestId("assistant-message-read-aloud"));
    expect(synth.speak).toHaveBeenCalledOnce();
    const queryKey = sessionKeys.transcript("workspace", "session");
    const queryFn = vi
      .fn()
      .mockRejectedValueOnce(new SessionApiError("Forbidden", 403))
      .mockRejectedValueOnce(new SessionApiError("Unavailable", 503));
    await act(async () => {
      view.queryClient.setQueryData(queryKey, { entries: [] });
      await view.queryClient
        .fetchQuery({ queryKey, queryFn, retry: 1, retryDelay: 0 })
        .catch(() => undefined);
    });
    expect(queryFn).toHaveBeenCalledTimes(2);
    expect(view.queryClient.getQueryData(queryKey)).toEqual({ entries: [] });
    expect(synth.cancel).toHaveBeenCalledOnce();
    expect(screen.queryByTestId("session-speech-controls")).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("assistant-message-read-aloud"));
    expect(synth.speak).toHaveBeenCalledOnce();
  });

  it("revokes cached inherited speech on the primary detail denial for the exact profile and computer", async () => {
    const synth = installSpeech(true);
    const view = render(<InheritedPane available />);
    fireEvent.click(screen.getByTestId("assistant-message-read-aloud"));
    expect(synth.speak).toHaveBeenCalledOnce();
    const profileKey = sessionSpeech.store.getSnapshot().context.key?.profileKey ?? "default";
    const primary = sessionKeys.byId("session", profileKey);
    const fail = (queryKey: readonly unknown[]) =>
      act(async () => {
        view.queryClient.setQueryData(queryKey, { id: "session" });
        await view.queryClient
          .fetchQuery({
            queryKey,
            queryFn: () => Promise.reject(new SessionApiError("Forbidden", 403)),
          })
          .catch(() => undefined);
      });
    await fail(sessionKeys.byId("session", "unrelated-profile"));
    await fail(sessionKeys.forComputer("other-computer").byId("session", profileKey));
    expect(synth.cancel).not.toHaveBeenCalled();
    await fail(primary);
    expect(view.queryClient.getQueryData(primary)).toEqual({ id: "session" });
    expect(synth.cancel).toHaveBeenCalledOnce();
    expect(screen.queryByTestId("session-speech-controls")).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("assistant-message-read-aloud"));
    expect(synth.speak).toHaveBeenCalledOnce();
  });

  it("does not displace authorized playback when another pane requests denied speech", async () => {
    const synth = installSpeech(true);
    const view = render(
      <>
        <div data-testid="authorized-pane">
          <Pane sessionId="authorized" />
        </div>
        <div data-testid="denied-pane">
          <InheritedPane available />
        </div>
      </>
    );
    await act(async () => {
      const queryKey = sessionKeys.transcript("workspace", "session");
      view.queryClient.setQueryData(queryKey, { pages: [], pageParams: [] });
      await view.queryClient
        .fetchQuery({
          queryKey,
          queryFn: () => Promise.reject(new SessionApiError("Forbidden", 403)),
        })
        .catch(() => undefined);
    });
    const authorized = within(screen.getByTestId("authorized-pane"));
    const denied = within(screen.getByTestId("denied-pane"));
    fireEvent.click(authorized.getByTestId("assistant-message-read-aloud"));
    expect(synth.speak).toHaveBeenCalledOnce();
    fireEvent.click(denied.getByTestId("assistant-message-read-aloud"));
    expect(synth.speak).toHaveBeenCalledOnce();
    expect(synth.cancel).not.toHaveBeenCalled();
    expect(authorized.getByTestId("session-speech-controls")).toBeInTheDocument();
    expect(denied.queryByTestId("session-speech-controls")).not.toBeInTheDocument();
    expect(sessionSpeech.store.getSnapshot().context.key?.sessionId).toBe("authorized");
  });

  it("does not displace playback when a replacement's compatible local voice has disappeared", () => {
    const synth = installSpeech(true);
    render(
      <>
        <div data-testid="playing-pane">
          <Pane sessionId="playing" />
        </div>
        <div data-testid="replacement-pane">
          <Pane sessionId="replacement" />
        </div>
      </>
    );
    const playing = within(screen.getByTestId("playing-pane"));
    const replacement = within(screen.getByTestId("replacement-pane"));
    fireEvent.click(playing.getByTestId("assistant-message-read-aloud"));
    expect(synth.speak).toHaveBeenCalledOnce();
    // The OS voice list changes before voiceschanged reaches the renderer.
    synth.getVoices = () => [];
    const readAloud = replacement.getByTestId("assistant-message-read-aloud");
    expect(readAloud).toBeEnabled();
    fireEvent.click(readAloud);
    expect(synth.speak).toHaveBeenCalledOnce();
    expect(synth.cancel).not.toHaveBeenCalled();
    expect(playing.getByTestId("session-speech-controls")).toBeInTheDocument();
    expect(replacement.queryByTestId("session-speech-controls")).not.toBeInTheDocument();
  });

  it("allows a foreign read-only history after the expected scoped miss, but stops on aggregate denial", async () => {
    const synth = installSpeech(true);
    const view = render(
      <SessionChatRuntimeProvider
        session={{
          ...primarySessionFixture,
          id: "session",
          workspace_id: "workspace",
          profile_name: "foreign-profile",
        }}
        sessionId="session"
        workspaceId="workspace"
        liveTailEnabled={false}
        readOnly
      >
        <InheritedPane available readOnly />
      </SessionChatRuntimeProvider>
    );
    const fail = (queryKey: readonly unknown[], status: number) =>
      act(async () => {
        await view.queryClient
          .fetchQuery({
            queryKey,
            queryFn: () => Promise.reject(new SessionApiError("Read failed", status)),
          })
          .catch(() => undefined);
      });
    await fail(sessionKeys.byId("session", "default"), 404);
    fireEvent.click(screen.getByTestId("assistant-message-read-aloud"));
    expect(sessionSpeech.store.getSnapshot().context.key?.profileKey).toBe(PROFILE_AGGREGATE);
    expect(synth.speak).toHaveBeenCalledOnce();
    await fail(sessionKeys.byId("session", PROFILE_AGGREGATE), 403);
    expect(synth.cancel).toHaveBeenCalledOnce();
  });

  it("retains an owner denial across temporary errors, remounts and manual writes until a successful owner reread", async () => {
    const synth = installSpeech(true);
    const first = render(<InheritedPane available />);
    const queryClient = first.queryClient;
    const queryKey = sessionKeys.transcript("workspace", "session");
    const reread = (status: number) =>
      act(async () => {
        await queryClient
          .fetchQuery({
            queryKey,
            queryFn: () => Promise.reject(new SessionApiError("Read failed", status)),
          })
          .catch(() => undefined);
      });
    act(() => {
      queryClient.setQueryData(queryKey, { pages: [], pageParams: [] });
    });
    fireEvent.click(screen.getByTestId("assistant-message-read-aloud"));
    await reread(403);
    expect(synth.cancel).toHaveBeenCalledOnce();

    first.unmount();
    await reread(503);
    const second = render(<InheritedPane available />, queryClient);
    fireEvent.click(screen.getByTestId("assistant-message-read-aloud"));
    expect(synth.speak).toHaveBeenCalledOnce();
    expect(screen.queryByTestId("session-speech-controls")).not.toBeInTheDocument();
    act(() => {
      queryClient.setQueryData(queryKey, { pages: [], pageParams: [] });
      queryClient.removeQueries({ queryKey, exact: true });
    });
    fireEvent.click(screen.getByTestId("assistant-message-read-aloud"));
    expect(synth.speak).toHaveBeenCalledOnce();
    second.unmount();

    await act(async () => {
      await queryClient.fetchQuery({
        queryKey,
        queryFn: async () => ({ pages: [], pageParams: [] }),
      });
    });
    render(<InheritedPane available />, queryClient);
    expect(synth.speak).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByTestId("assistant-message-read-aloud"));
    expect(synth.speak).toHaveBeenCalledTimes(2);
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
