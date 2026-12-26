import { useCurrentWindowLiveDataEnabled } from "../../hooks/use-window-live-data-enabled";
import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { AuiConfig, AuiProvider } from "@assistant-ui/react";
import { Button } from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";

import { SessionNativeSubagentActivity } from "@/components/assistant-ui/session-native-subagent-activity";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  SessionChatRuntimeProvider,
  SessionDecisionDock,
  sessionDetailOptions,
  type SubagentNavigation,
  type SubagentView,
} from "@/systems/session";

import { SessionThread } from "./session-thread-lazy";

function SubagentTranscript({
  subagent,
  workspaceId,
  navigation,
  embedded,
  decisions,
}: {
  subagent: SubagentView;
  workspaceId: string;
  navigation: SubagentNavigation;
  embedded: boolean;
  decisions: boolean;
}) {
  const locale = useLocale();
  const liveEnabled = useCurrentWindowLiveDataEnabled();
  const childId =
    subagent.origin === "provider_native"
      ? subagent.parent_session_id
      : (subagent.child_session_id ?? "");
  const computerId = useCurrentComputerId();
  const query = useQuery(sessionDetailOptions(workspaceId, childId, computerId));
  if (!childId)
    return (
      <p role="status" className="p-4 text-small-body text-muted-foreground">
        {(!embedded && subagent.error) ||
          (subagent.status === "queued" || subagent.status === "running"
            ? m.shell_apps_waiting_for_the_subagent_session_to_start({}, { locale })
            : m.shell_apps_no_session_was_created_for_this_subagent({}, { locale }))}
      </p>
    );
  if (query.isError)
    return (
      <div
        role="alert"
        className="flex min-h-0 flex-col items-start gap-2 overflow-y-auto p-4 wrap-anywhere"
      >
        <p>{m.shell_apps_couldnt_load_the_subagent_session({}, { locale })}</p>
        <Button variant="ghost" onClick={() => void query.refetch()}>
          {m.shell_apps_try_again({}, { locale })}
        </Button>
      </div>
    );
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
 * `_uiux.md` S5); a provider-native subagent never shows them.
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
  return (
    <AuiProvider extends={null} config={AuiConfig({})}>
      <SubagentTranscript
        embedded={embedded}
        navigation={navigation}
        subagent={subagent}
        workspaceId={workspaceId}
        decisions={decisions && subagent.origin !== "provider_native"}
      />
    </AuiProvider>
  );
}
