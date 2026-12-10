import { useQuery } from "@tanstack/react-query";

import { isRemoteComputerId } from "@/lib/computer-scope";
// Deep imports: the session-panels barrel reaches the panel blocks, which read sessions through
// this system, so a barrel edge here would close a cycle.
import { panelIcon } from "@/systems/session-panels/lib/panel-icon";
import { sessionPanelsOptions } from "@/systems/session-panels/lib/query-options";

import { annotatedGroupSummary } from "../lib/session-annotated-fold";
import type { SessionPayload } from "../types";

export function useAnnotatedGroupSummary(session: SessionPayload) {
  const annotation = session.annotation;
  const workspaceId = session.workspace_id ?? "";
  const enabled = Boolean(
    annotation &&
    !annotation.fold &&
    session.annotated &&
    !session.archived_at &&
    !isRemoteComputerId(session.computerId)
  );
  const { data } = useQuery(
    sessionPanelsOptions(
      {
        workspaceId,
        sessionId: session.id,
        profile: session.profile_name,
      },
      enabled
    )
  );
  const panel = enabled ? data?.find(item => item.extension === annotation?.namespace) : undefined;
  return annotatedGroupSummary(
    session,
    panel && { icon: panelIcon(panel.icon), count: panel.badge?.count }
  );
}
