import { useCurrentWindowLiveDataEnabled } from "../../hooks/use-window-live-data-enabled";
import * as m from "@compozy/i18n/messages/shell_apps";
import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { AuiConfig, AuiProvider } from "@assistant-ui/react";
import { Button } from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef } from "react";

import { SessionNativeSubagentActivity } from "@/components/assistant-ui/session-native-subagent-activity";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { normalizeComputerId } from "@/lib/computer-scope";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import {
  SessionChatRuntimeProvider,
  SessionDecisionDock,
  sessionDetailOptions,
  useSubagentTarget,
  type SubagentNavigation,
  type SubagentNavigationTarget,
  type SubagentView,
} from "@/systems/session";

import { SessionThread } from "./session-thread-lazy";

/** The session that holds the work of the subagent; empty until one exists. */
function transcriptSessionId(subagent: SubagentView, target: SubagentNavigationTarget | null) {
  if (subagent.origin === "provider_native") return subagent.parent_session_id;
  return subagent.computer ? (target?.sessionId ?? "") : (subagent.child_session_id ?? "");
}

/** Why no transcript shows. */
function noTranscriptText(subagent: SubagentView, locale: Locale): string {
  const { computer, status } = subagent;
  if (computer?.connection === "removed") {
    return m.shell_apps_subagent_computer_removed({ computer: computer.name }, { locale });
  }
  return status === "queued" || status === "running"
    ? m.shell_apps_waiting_for_the_subagent_session_to_start({}, { locale })
    : m.shell_apps_no_session_was_created_for_this_subagent({}, { locale });
}

/** The text that arrived before the link ended stays on this computer. */
function ArrivedText({ subagent }: { subagent: SubagentView }) {
  const text = subagent.result || subagent.result_preview || subagent.progress;
  return text ? <p className="text-pretty whitespace-pre-wrap text-fg-2">{text}</p> : null;
}

function SubagentTranscriptFailure({
  subagent,
  onRetry,
}: {
  subagent: SubagentView;
  onRetry: () => void;
}) {
  const locale = useLocale();
  const { computer } = subagent;
  const offline = computer?.connection === "offline";
  const wasOffline = useRef(offline);
  // The read failed while the computer was away. Its return starts one new read.
  useEffect(() => {
    const returned = wasOffline.current && !offline;
    wasOffline.current = offline;
    if (returned) onRetry();
  }, [offline, onRetry]);
  return (
    <div
      role="alert"
      className="flex min-h-0 flex-col items-start gap-2 overflow-y-auto p-4 wrap-anywhere"
    >
      <p>
        {computer && offline
          ? m.shell_apps_subagent_computer_offline({ computer: computer.name }, { locale })
          : m.shell_apps_couldnt_load_the_subagent_session({}, { locale })}
      </p>
      <Button variant="ghost" onClick={onRetry}>
        {m.shell_apps_try_again({}, { locale })}
      </Button>
    </div>
  );
}

function SubagentTranscript({
  subagent,
  target,
  workspaceId,
  navigation,
  embedded,
  decisions,
}: {
  subagent: SubagentView;
  target: SubagentNavigationTarget | null;
  workspaceId: string;
  navigation: SubagentNavigation;
  embedded: boolean;
  decisions: boolean;
}) {
  const locale = useLocale();
  const liveEnabled = useCurrentWindowLiveDataEnabled();
  const childId = transcriptSessionId(subagent, target);
  const computerId = useCurrentComputerId();
  const query = useQuery(sessionDetailOptions(workspaceId, childId, computerId));
  if (!childId)
    return (
      <div className="flex min-h-0 flex-col gap-2 overflow-y-auto p-4 text-small-body wrap-anywhere">
        <p role="status" className="text-muted-foreground">
          {(!embedded && subagent.error) || noTranscriptText(subagent, locale)}
        </p>
        {subagent.computer ? <ArrivedText subagent={subagent} /> : null}
      </div>
    );
  if (query.isError)
    return <SubagentTranscriptFailure onRetry={() => void query.refetch()} subagent={subagent} />;
  if (!query.data)
    return (
      <p role="status" className="p-4 text-small-body text-muted-foreground">
        {m.shell_apps_loading_session({}, { locale })}
      </p>
    );
  const session = query.data;
  if (subagent.origin === "provider_native")
    return (
      <SessionChatRuntimeProvider
        key={childId}
        sessionId={childId}
        workspaceId={workspaceId}
        liveTailEnabled={liveEnabled}
        readOnly
      >
        <SessionNativeSubagentActivity
          key={subagent.id}
          embedded={embedded}
          subagent={subagent}
          workspaceId={workspaceId}
        />
      </SessionChatRuntimeProvider>
    );
  return (
    <SessionChatRuntimeProvider
      key={childId}
      sessionId={childId}
      workspaceId={workspaceId}
      liveTailEnabled={liveEnabled}
      readOnly
    >
      <SessionThread
        readOnly
        canPrompt={false}
        liveDataEnabled={liveEnabled}
        sessionId={childId}
        workspaceId={workspaceId}
        agentName={session.agent_name}
        acpSessionId={session.runtime.acp_session_id}
        sessionState={session.state}
        failure={session.failure}
        subagentNavigation={navigation}
      />
      {decisions ? (
        <div className="shrink-0 px-3 pb-3" data-testid="side-subagent-decision-dock">
          <SessionDecisionDock
            enabled={liveEnabled}
            sessionId={childId}
            workspaceId={workspaceId}
          />
        </div>
      ) : null}
    </SessionChatRuntimeProvider>
  );
}

/**
 * A subagent's own transcript in a fresh assistant-ui scope. `decisions` docks the delegated
 * child's pending permissions and questions under its read-only transcript (side chat drill-in,
 * `_uiux.md` S5) and under the one of a child on another computer; a provider-native subagent never
 * shows them.
 */
export function SubagentContent({
  subagent,
  workspaceId,
  navigation,
  embedded = false,
  decisions = false,
}: {
  subagent: SubagentView;
  workspaceId: string;
  navigation: SubagentNavigation;
  embedded?: boolean;
  decisions?: boolean;
}) {
  const surfaceComputerId = useCurrentComputerId();
  const target = useSubagentTarget()(subagent, workspaceId);
  // The session of a child on another computer is read, followed and answered there.
  const remote = subagent.computer ? target : null;
  return (
    <ComputerScopeContext
      value={remote ? normalizeComputerId(remote.computerId) : surfaceComputerId}
    >
      <AuiProvider extends={null} config={AuiConfig({})}>
        <SubagentTranscript
          embedded={embedded}
          navigation={navigation}
          subagent={subagent}
          target={target}
          workspaceId={remote?.workspaceId ?? workspaceId}
          decisions={decisions && subagent.origin !== "provider_native"}
        />
      </AuiProvider>
    </ComputerScopeContext>
  );
}
