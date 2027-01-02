import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { FileText } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

/** The agent whose HEARTBEAT.md has the actions. */
export interface HeartbeatOwner {
  name: string;
  /** `""` for User. */
  workspaceId: string;
  profile?: string;
  computerId?: ComputerId;
}

/** Opens the page where a person writes and approves actions. Another computer has its own page. */
export function OpenHeartbeatButton({
  agent,
  className,
}: {
  agent: HeartbeatOwner;
  className?: string;
}) {
  const locale = useLocale();
  if (isRemoteComputerId(normalizeComputerId(agent.computerId))) return null;
  return (
    <Button
      className={className}
      data-testid="automation-open-heartbeat"
      nativeButton={false}
      render={
        <Link
          params={{ name: agent.name, page: "check-ins" }}
          search={{
            ...(agent.workspaceId ? { workspace: agent.workspaceId } : {}),
            ...(agent.profile ? { profile: agent.profile } : {}),
          }}
          to="/agents/$name/$page"
        />
      }
      size="xs"
      variant="secondary"
    >
      <FileText aria-hidden="true" />
      {m.automation_open_heartbeat({}, { locale })}
    </Button>
  );
}
