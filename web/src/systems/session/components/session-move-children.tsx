import type { ComputerId } from "@/lib/computer-scope";

import { useSessionMoveChildren } from "../hooks/use-session-move-children";
import type { SessionPayload } from "../types";
import { SessionMoveChildrenView } from "./session-move-children-view";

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
