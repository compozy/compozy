import { useMutation, useQuery } from "@tanstack/react-query";

import {
  cancelSessionMove,
  startSessionMove,
  type StartSessionMoveRequest,
} from "../adapters/session-move-api";
import { confirmSessionMoveWriters } from "../adapters/session-move-pending-api";
import { sessionMoveStatusOptions } from "../lib/session-move-query-options";

/**
 * One move's requests on the controller: start, cancel, the writer re-confirm, and the move record
 * the dialog follows while the move runs (`_uiux.md` S3).
 */
export function useSessionMoveRun(moveId: string | null) {
  const status = useQuery(sessionMoveStatusOptions(moveId));
  const start = useMutation({
    mutationFn: (body: StartSessionMoveRequest) => startSessionMove(body),
  });
  const cancel = useMutation({ mutationFn: (id: string) => cancelSessionMove(id) });
  const confirm = useMutation({
    mutationFn: ({
      id,
      body,
    }: {
      id: string;
      body: { writers_revision: number; confirmed_writers: string[] };
    }) => confirmSessionMoveWriters(id, body),
  });
  return { status, start, cancel, confirm };
}
