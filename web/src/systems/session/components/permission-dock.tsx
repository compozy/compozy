import * as m from "@compozy/i18n/messages/transcript_cards";
import { isReachRequest, reachQuestion, type PermissionRequest } from "@compozy/client-core";
import { useLocale } from "@compozy/i18n/react";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  reachTerminalPermissionDetail,
  terminalBlockedRememberedDecisions,
  terminalIdFromDetail,
  terminalPermissionDetail,
  useKnownTerminalTitle,
} from "@/systems/terminal/parts";

import { usePermissionDock } from "../hooks/use-permission-dock";
import { useReachPlace } from "../hooks/use-reach-place";
import { useSession } from "../hooks/use-sessions";
import { PermissionDockView } from "./permission-dock-view";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";

export interface PermissionDockProps {
  enabled?: boolean;
  permission: PermissionRequest;
  sessionId: string;
  workspaceId: string;
  /** "1/N" when more decisions wait behind this one. */
  countLabel: string | null;
  onResolved: () => void;
}

/**
 * The pending permission as a composer-docked approval card: the tool's
 * identity well + the ask, the subject on the sunken inset, then the pill
 * actions with the inverted "Allow once" last. Buttons render only for the
 * decisions the runtime offers; reject-always lives behind the reject split
 * menu on ordinary asks; digit keys 1–5 decide directly (ignoring focused
 * inputs) and each button shows its digit. Exec that always asks withholds
 * both remembered polarities. A reach question names the place and shows the
 * action itself, so one answer covers both; its "Reject" is always offered.
 *
 * Host chrome stays Dock — the live decision surface. Terminal facts flavor
 * the body as an attention-row read inside that host.
 */
export function PermissionDock({
  enabled = true,
  permission: request,
  sessionId,
  workspaceId,
  countLabel,
  onResolved,
}: PermissionDockProps) {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const reach = reachQuestion(request);
  const permission = reach?.action ?? request;
  const place = useReachPlace(reach?.place ?? null, computerId);
  // The runtime classification governs both the visible actions and keyboard
  // shortcuts. A hidden remembered decision must not remain reachable by key.
  const toolName = permission.toolId ?? permission.toolName;
  const reachDetail = reach ? reachTerminalPermissionDetail(toolName, permission.toolInput) : null;
  const isReach = isReachRequest(request);
  const terminalDetail = isReach
    ? reachDetail
    : terminalPermissionDetail(toolName, permission.toolInput);
  const blockedDecisions = isReach ? [] : terminalBlockedRememberedDecisions(terminalDetail);
  const { decide, decisionOptions, isResolved, isSubmitting, isUnavailable, subject } =
    usePermissionDock({
      enabled,
      permission,
      sessionId,
      workspaceId,
      onResolved,
      blockedDecisions,
    });
  const session = useSession(sessionId);
  const sessionAgent = session.data?.agent_name?.trim() ?? "";
  const agent = useAgentIdentityView(sessionAgent, {
    workspace: workspaceId,
    profile: session.data?.profile_name,
    computerId,
    enabled: Boolean(sessionAgent),
  });
  const agentName = sessionAgent
    ? agent.label
    : reach?.agent || m.transcript_cards_the_agent_2({}, { locale });
  const catalogTitle = useKnownTerminalTitle(
    workspaceId,
    session.data?.profile_name,
    terminalDetail ? terminalIdFromDetail(terminalDetail) : null,
    computerId
  );

  if (isResolved || isUnavailable) {
    return null;
  }

  return (
    <PermissionDockView
      agentName={agentName}
      catalogTitle={catalogTitle}
      countLabel={countLabel}
      decide={decide}
      decisionOptions={decisionOptions}
      isSubmitting={isSubmitting}
      permission={permission}
      place={place}
      subject={subject}
      terminalDetail={terminalDetail}
    />
  );
}
