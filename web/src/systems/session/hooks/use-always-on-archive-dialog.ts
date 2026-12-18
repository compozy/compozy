import { createStore } from "@xstate/store";

import type { ComputerId } from "@/lib/computer-scope";

import type { SessionPayload } from "../types";

export interface AlwaysOnArchiveDialogTarget {
  session: SessionPayload;
  title: string;
  computerId?: ComputerId;
}

export const alwaysOnArchiveDialogStore = createStore({
  context: { target: null as AlwaysOnArchiveDialogTarget | null },
  on: {
    opened: (_context, event: { target: AlwaysOnArchiveDialogTarget }) => ({
      target: event.target,
    }),
    closed: () => ({ target: null }),
  },
});

export function requestAlwaysOnArchiveDialog(target: AlwaysOnArchiveDialogTarget): void {
  alwaysOnArchiveDialogStore.trigger.opened({ target });
}

export function closeAlwaysOnArchiveDialog(): void {
  alwaysOnArchiveDialogStore.trigger.closed();
}
