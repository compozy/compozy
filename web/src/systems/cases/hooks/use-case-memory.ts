/** What this window remembers about the case screens. Another window has its own choices. */
import { useSelector } from "@xstate/store-react";

import { useWorktreeScopeId } from "@/hooks/use-window-scope";

import { caseMemory, memoryOf } from "../lib/view-memory";

export function useCaseMemory() {
  const window = useWorktreeScopeId();
  const memory = useSelector(caseMemory, state => memoryOf(state.context, window));
  return { window, memory };
}
