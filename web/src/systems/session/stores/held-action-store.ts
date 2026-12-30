import { createStoreLogic } from "@xstate/store";

interface Draft {
  mode: "view" | "edit" | "deny";
  edits: Record<string, string>;
  note: string;
  submitted?: Record<string, string>;
}

const initial: Draft = { mode: "view", edits: {}, note: "" };

// A draft belongs to one mounted request. Only a decision reaches the server.
export const heldActionLogic = createStoreLogic({
  context: initial,
  on: {
    edit: (): Draft => ({ ...initial, mode: "edit" }),
    deny: (): Draft => ({ ...initial, mode: "deny" }),
    discard: () => initial,
    submit: draft => ({ ...draft, submitted: draft.edits }),
    change: (draft, event: { path: string; value: string }) => ({
      ...draft,
      edits: { ...draft.edits, [event.path]: event.value },
    }),
    explain: (draft, event: { note: string }) => ({
      ...draft,
      note: event.note,
      submitted: undefined,
    }),
  },
});
