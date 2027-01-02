import * as m from "@compozy/i18n/messages/transcript_cards";
import type { PermissionRequest } from "@compozy/client-core";
import { useLocale } from "@compozy/i18n/react";
import {
  terminalBlockedRememberedDecisions,
  terminalIdFromDetail,
  useKnownTerminalTitle,
} from "@/systems/terminal/parts";

import { useNativeAppAsk } from "../hooks/use-native-app-ask";
import { usePermissionAsk } from "../hooks/use-permission-ask";
import { usePermissionAsker } from "../hooks/use-permission-asker";
import { usePermissionDock } from "../hooks/use-permission-dock";
import { PermissionDockView } from "./permission-dock-view";

export interface PermissionDockProps {
  enabled?: boolean;
  onActivate?: () => void;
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
  onActivate,
  permission: request,
  sessionId,
  workspaceId,
  countLabel,
  onResolved,
}: PermissionDockProps) {
  const locale = useLocale();

  const { permission, isReach, reachAgent, place, terminalDetail } = usePermissionAsk(request);
  // The runtime classification governs both the visible actions and keyboard
  // shortcuts. A hidden remembered decision must not remain reachable by key.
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
  const { computerId, profile, sessionAgentName } = usePermissionAsker(sessionId, workspaceId);
  const appAction = useNativeAppAsk(permission, profile, computerId);
  const agentName =
    sessionAgentName ?? reachAgent ?? m.transcript_cards_the_agent_2({}, { locale });
  const catalogTitle = useKnownTerminalTitle(
    workspaceId,
    profile,
    terminalDetail ? terminalIdFromDetail(terminalDetail) : null,
    computerId
  );

  if (isResolved || isUnavailable) {
    return null;
  }

  return (
    <PermissionDockView
      onActivate={onActivate}
      agentName={agentName}
      appAction={appAction}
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
