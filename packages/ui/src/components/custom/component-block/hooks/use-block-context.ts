import { useContext } from "react";

import { BlockActionsContext, BlockDraftContext, BlockSourcesContext } from "../block-context";

export function useBlockActions() {
  return useContext(BlockActionsContext);
}

export function useBlockSources() {
  return useContext(BlockSourcesContext);
}

export function useBlockDraft() {
  return useContext(BlockDraftContext);
}
