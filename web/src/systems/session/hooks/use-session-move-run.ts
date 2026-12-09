import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import {
  cancelSessionMove,
  confirmSessionMoveWriters,
  startSessionMove,
  type ConfirmSessionMoveRequest,
  type StartSessionMoveRequest,
} from "../adapters/session-move-api";
import { sessionMoveKeys, sessionMoveStatusOptions } from "../lib/session-move-query-options";

/**
 * One move's requests on the controller: start, cancel, the writer re-confirm, and the move record
 * the dialog follows while the move runs (`_uiux.md` S3).
 */
export function useSessionMoveRun(moveId: string | null) {
  const queryClient = useQueryClient();
  const status = useQuery(sessionMoveStatusOptions(moveId));
  const start = useMutation({
    mutationFn: (body: StartSessionMoveRequest) => startSessionMove(body),
    onSuccess: started => {
      void queryClient.invalidateQueries({ queryKey: sessionMoveKeys.status(started.move_id) });
    },
  });
  const cancel = useMutation({
    mutationFn: (id: string) => cancelSessionMove(id),
    onSuccess: (_, id) => {
      void queryClient.invalidateQueries({ queryKey: sessionMoveKeys.status(id) });
    },
  });
  const confirm = useMutation({
    mutationFn: ({ id, body }: { id: string; body: ConfirmSessionMoveRequest }) =>
      confirmSessionMoveWriters(id, body),
    onSuccess: (_, { id }) => {
      void queryClient.invalidateQueries({ queryKey: sessionMoveKeys.status(id) });
    },
  });
  return { status, start, cancel, confirm };
}
