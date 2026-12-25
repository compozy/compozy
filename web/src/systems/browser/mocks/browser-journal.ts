import type { JournalProps } from "../components/browser-journal-page";
import { journalDay, type JournalItem } from "../components/browser-journal-rows";
import { checkout, session } from "./browser-fixtures";

const noop = () => undefined;
export function journalFixture(state: string, viewer = false): JournalProps {
  const now = new Date();
  const count =
    state === "scale"
      ? 1000
      : state === "run"
        ? 12
        : ["loading", "empty", "filtered", "error"].includes(state)
          ? 0
          : 5;
  const items = Array.from({ length: count }, (_, index): JournalItem => {
    const actor = index % 3 === 0 && state !== "run" ? "You" : "Atlas";
    const date = new Date(now.getTime() - (state === "run" ? 1000 : 120000) * index);
    const title = index % 2 === 0 ? "Clicked the Pay button" : "Visited checkout";
    return {
      entry: {
        id: "entry-" + index,
        summary: title,
        url: checkout,
        tab_id: "checkout",
        artifact_id: "",
        created_at: date.toISOString(),
        kind: state === "run" || index % 2 === 0 ? "act" : "navigate",
      },
      day: journalDay(date.toISOString(), now),
      title,
      tab: "Checkout · localhost:5173",
      actor,
      session,
      sessionId: "checkout-session",
      open: true,
      duration: 45,
      outcome: "ok",
    };
  });
  return {
    items,
    filters: state === "filtered" ? { q: "missing" } : {},
    tabs: [{ value: "checkout", label: "Checkout", count, detail: "localhost:5173 · Open" }],
    sessions: [{ value: "checkout-session", label: session, count }],
    actors: [],
    kinds: [{ value: "act", label: "Action", count }],
    onChange: noop,
    onStart: noop,
    onMore: noop,
    onRetry: noop,
    onOpenTab: noop,
    onOpenSession: noop,
    onExport: viewer ? undefined : noop,
    failed: state === "error" || state === "stale",
    loading: state === "loading",
    exporting: state === "exporting",
  };
}
