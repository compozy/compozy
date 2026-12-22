import { useCallback, useEffect, useMemo, useState, useSyncExternalStore } from "react";
import { AppState } from "react-native";

import { useDataSource } from "@/data/data-source-context";
import type { SessionRef } from "@/data/sessions";

import { ChangesList } from "./changes-list";
import { ChangesReader } from "./changes-reader";

export interface SessionChangesProps {
  session: SessionRef;
}

/**
 * The read-only changes of a session (Decision D9). It fills its screen and scrolls by itself. The
 * list reads again when the user pulls it, and when the app returns. Nothing goes to the disk.
 */
export function SessionChanges({ session }: SessionChangesProps) {
  const { sessions } = useDataSource();
  const { computerId, workspaceId, sessionId } = session;
  const reader = useMemo(
    () => new ChangesReader({ computerId, workspaceId, sessionId }, sessions),
    [computerId, workspaceId, sessionId, sessions]
  );
  const state = useSyncExternalStore(reader.subscribe, reader.getSnapshot);
  const [pulling, setPulling] = useState(false);

  useEffect(() => {
    void reader.refresh();
    const appState = AppState.addEventListener("change", next => {
      if (next === "active") void reader.refresh();
    });
    return () => appState.remove();
  }, [reader]);

  const refresh = useCallback(async () => {
    setPulling(true);
    await reader.refresh();
    setPulling(false);
  }, [reader]);

  return (
    <ChangesList
      state={state}
      pulling={pulling}
      onRefresh={() => void refresh()}
      onToggle={reader.toggle}
      onRetryDiff={reader.retryDiff}
    />
  );
}
