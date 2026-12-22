import { useEffect, useState, useSyncExternalStore } from "react";

import { useDataSource } from "@/data/data-source-context";
import type { SessionRef } from "@/data/sessions";
import { haptic } from "@/lib/haptics";

import type { RuntimeSheetProps } from "./runtime-sheet";
import { RuntimeStore } from "./runtime-store";

/** Connects the runtime sheet to one session. `onDone` runs after a change and after "Cancel". */
export function useRuntimeSheet(session: SessionRef, onDone: () => void): RuntimeSheetProps {
  const { sessions } = useDataSource();
  const [store] = useState(() => new RuntimeStore(sessions, session));
  const state = useSyncExternalStore(store.subscribe, store.getSnapshot);

  useEffect(() => void store.load(), [store]);

  const finish = async (change: Promise<boolean>) => {
    if (await change) {
      haptic("success");
      onDone();
    } else if (store.getSnapshot().error) {
      haptic("error");
    }
  };

  return {
    ...state,
    onChange: store.change,
    onSave: () => void finish(store.save()),
    onReset: () => void finish(store.reset()),
    onRetry: () => void store.load(),
    onCancel: onDone,
  };
}
