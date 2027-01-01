import { useSelector } from "@xstate/store-react";

import { restartDialogStore, type RestartDialogState } from "./restart-dialog-store";

export function useRestartDialogState<T>(selector: (state: RestartDialogState) => T): T {
  return useSelector(restartDialogStore, snapshot => selector(snapshot.context));
}
