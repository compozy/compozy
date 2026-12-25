import { createStore } from "@xstate/store";

import { onAccountScopeEvicted } from "@/lib/computer-scope";
import type { BrowserDownloadRow } from "../lib/browser-download";

interface DownloadsContext {
  /** The files that this client saves or knows, by tab key, newest first. */
  rows: Readonly<Record<string, readonly BrowserDownloadRow[]>>;
}

const maxRows = 100;

/** Files of each tab in this client. They stay while the operator looks at another tab. */
export const browserDownloadsStore = createStore({
  context: { rows: {} } as DownloadsContext,
  on: {
    /** A known file keeps its place in the list. */
    fileChanged: (context, { key, row }: { key: string; row: BrowserDownloadRow }) => {
      const rows = context.rows[key] ?? [];
      const known = rows.some(item => item.id === row.id);
      return {
        rows: {
          ...context.rows,
          [key]: known
            ? rows.map(item => (item.id === row.id ? row : item))
            : [row, ...rows].slice(0, maxRows),
        },
      };
    },
    fileRemoved: (context, { key, id }: { key: string; id: string }) => ({
      rows: {
        ...context.rows,
        [key]: (context.rows[key] ?? []).filter(item => item.id !== id),
      },
    }),
    /** A file in progress stays in the list. */
    filesCleared: (context, { key }: { key: string }) => ({
      rows: {
        ...context.rows,
        [key]: (context.rows[key] ?? []).filter(item => item.status === "progress"),
      },
    }),
    /** Without an id, the files that a new stream names again leave the list. */
    transferEnded: (context, { key, id }: { key: string; id?: string }) => ({
      rows: {
        ...context.rows,
        [key]: (context.rows[key] ?? []).filter(
          item => !item.transfer || (id ? item.id !== id : item.status !== "progress")
        ),
      },
    }),
    scopeEvicted: () => ({ rows: {} }),
  },
});

onAccountScopeEvicted(() => browserDownloadsStore.trigger.scopeEvicted());
