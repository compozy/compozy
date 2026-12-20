import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import type { ThreadMessage } from "@assistant-ui/react";
import { SessionSubagentsProvider, type SubagentView } from "@/systems/session";
import { useEffect } from "react";
import { useSelector, useStore } from "@xstate/store-react";
import { Button } from "@compozy/ui";
import { useSessionTranscriptThreadState } from "@/systems/session/hooks/use-session-transcript-thread-messages";
import { toTimelineParts } from "@/systems/session/lib/timeline-message-parts";
import { SessionThreadReadOnlyProvider } from "./session-thread-read-only-provider";
import { TimelineRowContext, timelineRowLogic } from "./hooks/use-timeline-row-context";
import { subagentPartData } from "./session-timeline-subagents";
import { deriveSessionRows } from "./session-timeline.logic";
import { SessionMessageText } from "./session-message-parts";
import { SessionTimelineRows } from "./session-timeline-render";

/** Native activity belongs to a tool call in the parent ledger, never a fabricated session. */
export function SessionNativeSubagentActivity({
  subagent,
  workspaceId,
  embedded = false,
}: {
  subagent: SubagentView;
  workspaceId: string;
  /** Inside the subagent's own panel, the launching call only repeats the panel's header. */
  embedded?: boolean;
}) {
  const locale = useLocale();

  const transcript = useSessionTranscriptThreadState();
  const store = useStore(timelineRowLogic, undefined);
  const expansion = useSelector(store, snapshot => snapshot.context);
  const { prompt, activity, hasInvocation } = nativeActivity(
    transcript.messages,
    subagent.id,
    embedded
  );
  const { hasOlder, isFetchingOlder, isError, loadOlder } = transcript;
  useEffect(() => {
    if (!hasInvocation && hasOlder && !isFetchingOlder && !isError) void loadOlder();
  }, [hasInvocation, hasOlder, isFetchingOlder, isError, loadOlder]);
  const rows = deriveSessionRows(
    activity,
    {
      locale,
      expandedWorkGroupIds: expansion.expandedWorkGroups,
      expandedChangedFilesIds: expansion.expandedChangedFiles,
    },
    locale
  );
  return (
    <SessionSubagentsProvider workspaceId={workspaceId} sessionId={subagent.parent_session_id}>
      <SessionThreadReadOnlyProvider readOnly>
        <TimelineRowContext value={store}>
          <div
            tabIndex={0}
            className="flex min-h-0 min-w-0 flex-1 flex-col gap-3 overflow-auto p-4 wrap-anywhere focus-visible:shadow-focus-inset focus-visible:outline-none"
            data-testid="native-subagent-activity"
          >
            {prompt ? (
              <section className="flex flex-col gap-1.5">
                <h4 className="text-transcript-meta text-muted-foreground">
                  {m.web_chat_asked_to({}, { locale })}
                </h4>
                <SessionMessageText text={prompt} authored />
              </section>
            ) : null}
            <NativeOutcome embedded={embedded} subagent={subagent} />
            <NativeActivityRows
              transcript={transcript}
              rows={rows}
              hasResult={Boolean(subagent.result || subagent.error)}
            />
          </div>
        </TimelineRowContext>
      </SessionThreadReadOnlyProvider>
    </SessionSubagentsProvider>
  );
}

function nativeActivity(messages: readonly ThreadMessage[], subagentId: string, embedded: boolean) {
  const parts = messages.flatMap(toTimelineParts);
  const owner = parts.map(subagentPartData).find(part => part?.subagent_id === subagentId);
  const toolId = owner?.tool_call_id;
  const call = parts.find(part => part.kind === "tool" && part.toolCallId === toolId);
  const prompt =
    call?.kind === "tool" && typeof call.args.prompt === "string" ? call.args.prompt : null;
  const parents = new Map(
    parts.flatMap(part =>
      part.kind === "tool" ? [[part.toolCallId, part.parentToolCallId] as const] : []
    )
  );
  const activity = toolId
    ? parts.filter(
        part =>
          (!embedded && part.kind === "tool" && part.toolCallId === toolId) ||
          descendsFrom(part.parentToolCallId, toolId, parents)
      )
    : [];
  return { prompt, activity, hasInvocation: call !== undefined };
}

function descendsFrom(
  parent: string | undefined,
  ancestor: string,
  parents: ReadonlyMap<string, string | undefined>
): boolean {
  const seen = new Set<string>();
  while (parent && !seen.has(parent)) {
    if (parent === ancestor) return true;
    seen.add(parent);
    parent = parents.get(parent);
  }
  return false;
}

function NativeOutcome({ subagent, embedded }: { subagent: SubagentView; embedded: boolean }) {
  const locale = useLocale();

  return (
    <>
      {subagent.result ? <SessionMessageText text={subagent.result} /> : null}
      {subagent.result_truncated ? (
        <p className="text-small-body text-muted-foreground">
          {m.web_chat_result_was_truncated({}, { locale })}
        </p>
      ) : null}
      {subagent.error && !embedded ? (
        <p role="alert" className="text-small-body text-destructive">
          {subagent.error}
        </p>
      ) : null}
    </>
  );
}

function NativeActivityRows({
  transcript,
  rows,
  hasResult,
}: {
  transcript: ReturnType<typeof useSessionTranscriptThreadState>;
  rows: ReturnType<typeof deriveSessionRows>;
  hasResult: boolean;
}) {
  const locale = useLocale();

  if (transcript.isError)
    return (
      <div role="alert">
        {m.web_chat_couldnt_load_subagent_activity({}, { locale })}{" "}
        <Button variant="ghost" onClick={transcript.retry}>
          {m.web_chat_try_again({}, { locale })}
        </Button>
      </div>
    );
  if (rows.length) return <SessionTimelineRows rows={rows} />;
  if (hasResult) return null;
  return (
    <p role="status" className="text-small-body text-muted-foreground">
      {transcript.isPending || transcript.isFetchingOlder
        ? m.web_chat_loading_activity({}, { locale })
        : m.web_chat_no_activity_has_been_reported_yet({}, { locale })}
    </p>
  );
}
