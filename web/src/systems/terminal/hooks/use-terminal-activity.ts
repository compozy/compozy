import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef } from "react";

import {
  terminalActivityQuery,
  terminalActivityRetryInterval,
  type TerminalProfileQueryScope,
} from "../lib/query-options";
import type { TerminalInfo } from "../types";

/** Update quickly after a submission. Keep kernel probes off hidden windows and keystrokes. */
export function useTerminalActivity(
  scope: TerminalProfileQueryScope,
  terminal: TerminalInfo,
  visible: boolean
) {
  const running = terminal.state === "running";
  // Use a separate key for the last prompt so a retained terminal reads once.
  const options = terminalActivityQuery(scope, terminal.id, !running);
  const enabled = visible && Boolean(scope.key.workspaceId && scope.params.profile && terminal.id);
  const { data, isError, error, refetch } = useQuery({
    ...options,
    enabled,
  });
  const pending = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(() => {
    return () => {
      if (pending.current !== null) clearTimeout(pending.current);
    };
  }, [
    enabled,
    running,
    terminal.id,
    scope.key.workspaceId,
    scope.key.profileKey,
    scope.computerId,
  ]);

  function observeInput(input: string) {
    if (isError && terminalActivityRetryInterval(error, 1) === false) return;
    if (!enabled || !running || !/[\r\n]/.test(input)) return;
    if (pending.current !== null) clearTimeout(pending.current);
    pending.current = setTimeout(() => {
      pending.current = null;
      void refetch({ cancelRefetch: false });
    }, 160);
  }
  return { activity: isError ? undefined : data, observeInput, options };
}
