import { useSelector, useStore } from "@xstate/store-react";
import { use } from "react";

import { PanelDraftsContext } from "../contexts/panel-drafts-context";
import { panelDraftsLogic, type PanelDraftsStore } from "../stores/panel-drafts-store";

export function usePanelDrafts(): PanelDraftsStore {
  const own = useStore(panelDraftsLogic);
  return use(PanelDraftsContext) ?? own;
}

/** The place of one text field in the drafts of the panel. */
export interface PanelDraftSlot {
  drafts: PanelDraftsStore;
  key: string;
  /** The text of a field that nobody edited. */
  start: string;
}

export interface UsePanelDraftResult {
  text: string;
  setText: (text: string) => void;
  /** Takes the text for a send. Call the result when the program accepted that text. */
  submit: () => () => void;
}

/** One unsent text. It stays when its field goes, for example with a change of the tab. */
export function usePanelDraft({ drafts, key, start }: PanelDraftSlot): UsePanelDraftResult {
  const text = useSelector(drafts, snapshot => snapshot.context.drafts[key]?.text) ?? start;
  return {
    text,
    setText: next => drafts.trigger.edited({ key, text: next }),
    submit: () => {
      const edit = drafts.getSnapshot().context.drafts[key]?.edit;
      return () => drafts.trigger.accepted({ key, edit });
    },
  };
}
