import type { ComputerId } from "@/lib/computer-scope";

import { useSessionMoveChildren } from "@/systems/session/hooks/use-session-move-children";
import type { SessionPayload } from "@/systems/session/types";
import { SessionMoveChildrenView } from "@/systems/session/components/session-move-children-view";

export function SessionMoveChildren({
  source,
  computerId,
  refresh,
}: {
  source: SessionPayload;
  computerId: ComputerId;
  refresh: () => Promise<unknown>;
}) {
  const { children, close, fetching, failed } = useSessionMoveChildren(source, computerId, refresh);
  return (
    <SessionMoveChildrenView
      items={children}
      fetching={fetching}
      failed={failed}
      pending={close.isPending}
      error={close.error?.message ?? null}
      onClose={close.mutate}
    />
  );
}
