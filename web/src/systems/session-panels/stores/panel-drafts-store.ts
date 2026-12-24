import { createStoreLogic } from "@xstate/store";

interface PanelDraft {
  text: string;
  /** The number of the edit that wrote the text. A send clears only the text that it sent. */
  edit: number;
}

interface TeamRecipient {
  /** The member or the group. Absent after the message went, or after the operator left it. */
  to?: string;
  /** The request that named it, so one request counts one time. */
  request: object;
}

interface PanelDraftsState {
  drafts: Readonly<Record<string, PanelDraft>>;
  /** Who gets the message that the operator writes, for each swarm. */
  recipients: Readonly<Record<string, TeamRecipient>>;
  edits: number;
}

function without<T>(record: Readonly<Record<string, T>>, key: string): Readonly<Record<string, T>> {
  const { [key]: _removed, ...rest } = record;
  return rest;
}

/** The key of one text field of a swarm. Each recipient has its own text. */
export function teamDraftKey(swarmId: string, to: string | undefined): string {
  return JSON.stringify([swarmId, to ?? null]);
}

/** Where a standard composer is. A composer below the tabs has no tab, so each tab shows its text. */
export function draftPlace(headerId: string | undefined, tabId?: string): string {
  return JSON.stringify([headerId ?? null, tabId ?? null]);
}

/** The key of a standard composer. Two composers can use one action ID, for example `reply`. */
export function composerDraftKey(place: string, blockId?: string, actionId?: string): string {
  return JSON.stringify([place, blockId ?? null, actionId ?? null]);
}

/** The unsent texts of one open panel. They live as long as the panel, and no other place has them. */
export const panelDraftsLogic = createStoreLogic({
  context: (): PanelDraftsState => ({ drafts: {}, recipients: {}, edits: 0 }),
  on: {
    edited: (state, { key, text }: { key: string; text: string }) => {
      const edits = state.edits + 1;
      return { ...state, edits, drafts: { ...state.drafts, [key]: { text, edit: edits } } };
    },
    /**
     * The program accepted the text of `edit`. A text that changed after the send stays. Without it,
     * the field of a swarm returns to the text that has no recipient.
     */
    accepted: (state, { key, edit }: { key: string; edit: number | undefined }) => {
      if (state.drafts[key]?.edit !== edit) return undefined;
      const recipients: Record<string, TeamRecipient> = { ...state.recipients };
      for (const [swarmId, { to, request }] of Object.entries(state.recipients)) {
        if (teamDraftKey(swarmId, to) === key) recipients[swarmId] = { request };
      }
      return { ...state, drafts: without(state.drafts, key), recipients };
    },
    /** Another surface asked to write to a member or a group. */
    addressed: (
      state,
      { swarmId, to, request }: { swarmId: string; to: string; request: object }
    ) => {
      const key = teamDraftKey(swarmId, to);
      const blank = !state.drafts[key]?.text.trim();
      return {
        ...state,
        drafts: blank ? without(state.drafts, key) : state.drafts,
        recipients: { ...state.recipients, [swarmId]: { to, request } },
      };
    },
    /**
     * No surface asks for a recipient now. Without own text for it, the field of the swarm returns to
     * the text that has no recipient. Both texts stay.
     */
    left: (state, { swarmId }: { swarmId: string }) => {
      const held = state.recipients[swarmId];
      if (held?.to === undefined) return undefined;
      const text = state.drafts[teamDraftKey(swarmId, held.to)]?.text.trim() ?? "";
      if (text !== "" && text !== `@${held.to}`) return undefined;
      return {
        ...state,
        recipients: { ...state.recipients, [swarmId]: { request: held.request } },
      };
    },
  },
});

export type PanelDraftsStore = ReturnType<typeof panelDraftsLogic.createStore>;
