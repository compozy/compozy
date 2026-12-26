import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { ReadonlyThreadProvider, ThreadPrimitive } from "@assistant-ui/react";
import { type ComponentProps, useId, useMemo } from "react";

import { Button, Spinner, TranscriptDisclosure } from "@compozy/ui";
import {
  type SessionInheritedTranscriptState,
  type SessionInheritedView,
  useSessionInheritedPredecessor,
  useSessionInheritedTranscript,
} from "@/systems/session";
import { SessionFilePathLinksProvider } from "@/systems/session/components/session-file-path-links-provider";
import { SessionRuntimeRenderProvider } from "@/systems/session/lib/session-runtime-render-context";
import { SessionThreadReadOnlyProvider } from "./session-thread-read-only-provider";
import {
  SpeechContext,
  SessionSpeechSourceContext,
} from "@/systems/session/lib/session-speech-context";
import { speechMessageHasFailedTurn } from "@/systems/session/lib/session-speech-failure";
import { useGuardInheritedSpeech } from "@/systems/session/hooks/use-inherited-speech";
import type { InheritedPredecessorMode } from "@/systems/session/hooks/use-session-inherited-transcript";

type MessageComponents = ComponentProps<typeof ThreadPrimitive.Unstable_MessageById>["components"];

const META_CLASS = "text-transcript-meta text-muted-foreground";

export interface SessionInheritedConversationProps {
  inherited: SessionInheritedView;
  /** The direct source: inherited rows resolve their attachments against it. */
  sourceSessionId: string;
  expanded: boolean;
  onToggle: () => void;
  /** The thread's own message renderer, reused read-only for the inherited rows. */
  messageComponents: MessageComponents;
}

/**
 * The conversation a continued or forked child inherited, above its origin
 * divider (#1885 C). Collapsed it is one counted sentence; expanded it reads the
 * source through the derive cut, tail first, and pages older rows on demand.
 * The rows sit on a hairline gutter, carry no fork/rewind actions, and are not
 * the child's: its search, outline and totals stay on its own messages.
 */
export function SessionInheritedConversation({
  inherited,
  sourceSessionId,
  expanded,
  onToggle,
  messageComponents,
}: SessionInheritedConversationProps) {
  const locale = useLocale();

  const panelId = useId();
  return (
    <section
      aria-label={m.web_chat_earlier_conversation({}, { locale })}
      className="flex flex-col pt-2"
      data-expanded={expanded ? "true" : "false"}
      data-find-skip=""
      data-testid="session-inherited-conversation"
    >
      <TranscriptDisclosure
        aria-controls={expanded ? panelId : undefined}
        data-testid="session-inherited-toggle"
        expanded={expanded}
        icon={null}
        label={inherited.label}
        onToggle={onToggle}
        variant="turn"
      />
      {expanded ? (
        <div
          className="mt-2 flex flex-col gap-2 border-s border-line-soft ps-4"
          data-testid="session-inherited-panel"
          id={panelId}
        >
          {inherited.agentLine ? (
            <p className={META_CLASS} data-testid="session-inherited-agent-line">
              {inherited.agentLine}
            </p>
          ) : null}
          {inherited.notCopiedLine ? (
            <p className={META_CLASS} data-testid="session-inherited-not-copied">
              {inherited.notCopiedLine}
            </p>
          ) : null}
          {inherited.nothingCopied ? null : (
            <InheritedRange
              followPredecessors={inherited.replacement === true}
              inherited={inherited}
              messageComponents={messageComponents}
              seen={[inherited.sessionId]}
              sourceSessionId={sourceSessionId}
            />
          )}
        </div>
      ) : null}
    </section>
  );
}

type InheritedRangeProps = Pick<
  SessionInheritedConversationProps,
  "inherited" | "messageComponents" | "sourceSessionId"
> & {
  followPredecessors: boolean;
  seen: readonly string[];
  /** Keep already-read ranges visible without network or speech after an outer denial. */
  retainedOnly?: boolean;
};

function predecessorReadMode(
  transcript: SessionInheritedTranscriptState,
  {
    followPredecessors,
    seen,
    sourceSessionId,
    retainedOnly,
  }: Pick<InheritedRangeProps, "followPredecessors" | "seen" | "sourceSessionId" | "retainedOnly">
): InheritedPredecessorMode {
  if (!followPredecessors || !transcript.rangeExhausted || seen.includes(sourceSessionId)) {
    return "idle";
  }
  if (retainedOnly || transcript.olderStatus === "unavailable") return "cached";
  return transcript.olderStatus === "exhausted" ? "discover" : "idle";
}

// Each link reads its original range through its own epoch, generation and cut.
function InheritedRange({
  followPredecessors,
  inherited,
  messageComponents,
  seen,
  sourceSessionId,
  retainedOnly = false,
}: InheritedRangeProps) {
  const { workspaceId } = inherited;
  const transcript = useSessionInheritedTranscript(inherited, !retainedOnly);
  const testSuffix = seen.length > 1 ? `-${sourceSessionId}` : "";
  const predecessorMode = predecessorReadMode(transcript, {
    followPredecessors,
    seen,
    sourceSessionId,
    retainedOnly,
  });
  if (retainedOnly && transcript.status !== "ready") return null;
  return (
    <>
      <InheritedPredecessor
        mode={predecessorMode}
        messageComponents={messageComponents}
        seen={seen}
        sourceSessionId={sourceSessionId}
        testSuffix={testSuffix}
        workspaceId={workspaceId}
      />
      <InheritedBody
        allowEmpty={inherited.replacement === true}
        retainedOnly={retainedOnly}
        inheritedPath={seen}
        messageComponents={messageComponents}
        sourceSessionId={sourceSessionId}
        transcript={transcript}
        testSuffix={testSuffix}
        workspaceId={workspaceId}
      />
    </>
  );
}

function InheritedPredecessor({
  mode,
  messageComponents,
  seen,
  sourceSessionId,
  testSuffix,
  workspaceId,
}: Omit<InheritedRangeProps, "followPredecessors" | "inherited" | "retainedOnly"> & {
  mode: InheritedPredecessorMode;
  testSuffix: string;
  workspaceId: string;
}) {
  const locale = useLocale();

  const predecessor = useSessionInheritedPredecessor(workspaceId, sourceSessionId, mode);
  switch (predecessor.status) {
    case "idle":
      return null;
    case "pending":
      return (
        <p className={META_CLASS} role="status">
          {m.web_chat_loading_the_earlier_conversation({}, { locale })}
        </p>
      );
    case "unavailable":
      return <InheritedUnavailable testSuffix={testSuffix} />;
    case "error":
      return <InheritedRetry retry={predecessor.retry} />;
    case "skip":
      return (
        <InheritedPredecessor
          mode={
            !seen.includes(predecessor.predecessorId) &&
            predecessor.predecessorId !== sourceSessionId
              ? mode
              : "idle"
          }
          messageComponents={messageComponents}
          seen={[...seen, sourceSessionId]}
          sourceSessionId={predecessor.predecessorId}
          testSuffix={testSuffix}
          workspaceId={workspaceId}
        />
      );
    case "ready":
      return (
        <InheritedRange
          followPredecessors
          retainedOnly={mode === "cached"}
          inherited={predecessor.inherited}
          messageComponents={messageComponents}
          seen={[...seen, predecessor.inherited.sessionId]}
          sourceSessionId={predecessor.predecessorId}
        />
      );
  }
}

function inheritedSpeechAvailable(
  transcript: SessionInheritedTranscriptState,
  retainedOnly: boolean
) {
  return (
    !retainedOnly &&
    transcript.status !== "error" &&
    transcript.status !== "unavailable" &&
    transcript.olderStatus !== "unavailable"
  );
}

function InheritedBody({
  allowEmpty,
  retainedOnly,
  inheritedPath,
  transcript,
  testSuffix,
  sourceSessionId,
  workspaceId,
  messageComponents,
}: {
  allowEmpty: boolean;
  retainedOnly: boolean;
  inheritedPath: readonly string[];
  testSuffix: string;
  transcript: SessionInheritedTranscriptState;
  sourceSessionId: string;
  workspaceId: string;
  messageComponents: MessageComponents;
}) {
  const locale = useLocale();

  const speechSource = useMemo(
    () => ({ sourceSessionId, inheritedPath, inheritedWorkspaceId: workspaceId }),
    [sourceSessionId, inheritedPath, workspaceId]
  );
  const speechContext = useGuardInheritedSpeech(
    sourceSessionId,
    inheritedSpeechAvailable(transcript, retainedOnly),
    transcript.status === "ready"
      ? transcript.messages
          .filter(message => !speechMessageHasFailedTurn(message))
          .map(message => message.id)
      : undefined
  );

  if (transcript.status === "error") {
    return <InheritedRetry retry={transcript.retry} />;
  }
  if (
    transcript.status === "unavailable" ||
    (transcript.status === "ready" && !allowEmpty && transcript.messages.length === 0)
  ) {
    return <InheritedUnavailable testSuffix={testSuffix} />;
  }
  if (transcript.status !== "ready") {
    return (
      <p className={`flex items-center gap-2 ${META_CLASS}`} role="status">
        <Spinner aria-hidden="true" />
        {m.web_chat_loading_the_earlier_conversation({}, { locale })}
      </p>
    );
  }
  return (
    <>
      <InheritedOlderControl
        retainedOnly={retainedOnly}
        testSuffix={testSuffix}
        transcript={transcript}
      />
      <SessionRuntimeRenderProvider
        rewindBlocked
        sessionId={sourceSessionId}
        workspaceId={workspaceId}
      >
        {/* A path written in the source session opens against that session's root. */}
        <SessionFilePathLinksProvider>
          <SessionThreadReadOnlyProvider readOnly>
            <SpeechContext value={speechContext}>
              <SessionSpeechSourceContext value={speechSource}>
                <ReadonlyThreadProvider messages={transcript.messages}>
                  <div data-testid={`session-inherited-messages${testSuffix}`}>
                    {transcript.messages.map(message => (
                      <ThreadPrimitive.Unstable_MessageById
                        components={messageComponents}
                        key={message.id}
                        messageId={message.id}
                      />
                    ))}
                  </div>
                </ReadonlyThreadProvider>
              </SessionSpeechSourceContext>
            </SpeechContext>
          </SessionThreadReadOnlyProvider>
        </SessionFilePathLinksProvider>
      </SessionRuntimeRenderProvider>
    </>
  );
}

function InheritedRetry({ retry }: { retry: () => void }) {
  const locale = useLocale();

  return (
    <div className="flex items-center gap-2" role="alert">
      <span className={META_CLASS}>
        {m.web_chat_couldnt_load_the_earlier_conversation({}, { locale })}
      </span>
      <Button onClick={retry} size="xs" type="button" variant="ghost">
        {m.web_chat_try_again({}, { locale })}
      </Button>
    </div>
  );
}

function InheritedUnavailable({ testSuffix }: { testSuffix: string }) {
  const locale = useLocale();

  return (
    <p
      className={META_CLASS}
      data-testid={`session-inherited-unavailable${testSuffix}`}
      role="status"
    >
      {m.web_chat_the_source_conversation_is_no_longer_available_the({}, { locale })}
    </p>
  );
}

function InheritedOlderControl({
  transcript,
  testSuffix,
  retainedOnly,
}: {
  transcript: SessionInheritedTranscriptState;
  testSuffix: string;
  retainedOnly: boolean;
}) {
  const locale = useLocale();

  // The source went away after the tail loaded: the rows already read stay, paging stops.
  if (retainedOnly) return null;
  if (transcript.olderStatus === "unavailable")
    return <InheritedUnavailable testSuffix={testSuffix} />;
  if (transcript.olderStatus === "exhausted") return null;
  return (
    <div className="flex items-center gap-2">
      {transcript.olderStatus === "error" ? (
        <span className={META_CLASS} role="alert">
          {m.web_chat_couldnt_load_earlier_messages({}, { locale })}
        </span>
      ) : null}
      <Button
        aria-busy={transcript.olderStatus === "loading"}
        data-testid={`session-inherited-load-older${testSuffix}`}
        disabled={transcript.olderStatus === "loading"}
        onClick={transcript.loadOlder}
        size="xs"
        type="button"
        variant="ghost"
      >
        {transcript.olderStatus === "loading" ? <Spinner aria-hidden="true" /> : null}
        {transcript.olderStatus === "error"
          ? m.web_chat_try_again({}, { locale })
          : m.web_chat_show_earlier_messages({}, { locale })}
      </Button>
    </div>
  );
}
