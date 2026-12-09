import { useContext } from "react";

import {
  BlockActionsContext,
  BlockDraftContext,
  BlockSlotsContext,
  BlockSourcesContext,
} from "../block-context";

export function useBlockActions() {
  return useContext(BlockActionsContext);
}

export function useBlockSources() {
  return useContext(BlockSourcesContext);
}

export function useBlockDraft() {
  return useContext(BlockDraftContext);
}

export function useBlockSlots() {
  return useContext(BlockSlotsContext);
}
