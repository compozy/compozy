// Copy session-catalog.perf.ts, session-transcript.perf.ts and runtime-measure.ts unchanged
// into web/scripts/ on both revisions. Install dependencies and use the same Bun version
// and locale for both runs. From web/ run each script separately.
// bun run scripts/session-catalog.perf.ts
// bun run scripts/session-transcript.perf.ts
import type { OsAppId, OsWindow } from "../src/systems/os/lib/os-types";
import { appRunState, mruWindowInstance } from "../src/systems/os/lib/window-instance-lookup";
import { annotatedThreadBranches } from "../src/systems/session/lib/session-annotated-fold";
import {
  mergeTogetherFlatRows,
  type TogetherFlatPageEntry,
} from "../src/systems/session/lib/session-list-together";
import type { SessionPayload } from "../src/systems/session/types";

import { measure } from "./runtime-measure";

// Four individually ordered pages, interleaved globally. Each title ties across computers,
// with update time breaking ties. One computer has exhausted its cursor.
function pages(size: number): TogetherFlatPageEntry[] {
  const badges = ["needs-attention", "failed", "running", "idle"];
  return Array.from({ length: 4 }, (_, computer) => {
    const key = computer === 0 ? "local" : `cmp_${computer}`;
    const sessions = Array.from({ length: size }, (_, index) => {
      const rank = index * 4 + computer;
      const updated = Date.UTC(2026, 4, 1) - rank * 60_000;
      return {
        id: `session-${index}`,
        computerId: key,
        name: `Review change ${String(index).padStart(4, "0")}`,
        badge: badges[Math.floor((index * 4) / size)],
        created_at: new Date(updated - 3_600_000).toISOString(),
        updated_at: new Date(updated).toISOString(),
      } as SessionPayload;
    });
    return {
      source: { key, name: key, read: "ok" } as TogetherFlatPageEntry["source"],
      sessions,
      hasMore: computer !== 3,
      nextCursor: computer === 3 ? null : `page-${computer}`,
    };
  });
}

for (const size of [50, 250]) {
  const entries = pages(size);
  for (const sort of ["last_activity", "attention", "created", "name"] as const) {
    measure(`together/${sort}/4x${size}`, size === 50 ? 50 : 10, () => {
      const page = mergeTogetherFlatRows(entries, sort);
      // The control revision returns only the rows.
      return Array.isArray(page) ? page.length : page.rows.length;
    });
  }
}

// Members with a branching helper tree, plus one long delegation chain for comparison.
function foldCase(name: string, members: number, width: number, fanout: number) {
  const children: SessionPayload[] = [];
  for (let member = 0; member < members; member++) {
    for (let i = 0; i < width; i++) {
      const parent = Math.floor((i - 1) / fanout);
      children.push({
        id: `m${member}-${i}`,
        tree_parent_session_id: i === 0 ? "lead" : `m${member}-${parent}`,
        annotation: { namespace: "swarm", key: "group", kind: "member", fold: true },
      } as SessionPayload);
    }
  }
  measure(`fold/${name}/${children.length}`, fanout === 1 ? 10 : 200, () => {
    const { top, nested } = annotatedThreadBranches(children);
    return top.length + nested.size + (nested.get("m0-0")?.length ?? 0);
  });
}

foldCase("shallow", 12, 5, 4);
foldCase("branching", 8, 31, 2);
foldCase("chain", 1, 128, 1);

// Rebuild the projection on each measurement, just as the manager does on a snapshot.
// Read the dock states independently of the last-focused instance lookup.
const apps: OsAppId[] = [
  "dashboard",
  "session",
  "terminal",
  "agents",
  "files",
  "loops",
  "automations",
  "marketplace",
  "vault",
  "usage",
  "settings",
  "new-tab",
];
for (const size of [32, 256]) {
  const windows: Record<string, OsWindow> = {};
  const focusOrder: string[] = [];
  for (let i = 0; i < size; i++) {
    const id = "w-" + String((i * 73) % size).padStart(4, "0");
    windows[id] = {
      id,
      app: i % 3 ? "session" : apps[(i / 3) % 8],
      instanceKey: "instance-" + i,
    } as OsWindow;
    focusOrder.unshift(id);
  }
  measure(`windows/dock/${size}`, 200, () => {
    const snapshot = { ...windows };
    let result = 0;
    for (const app of apps) {
      const state = appRunState(snapshot, focusOrder[0]!, app);
      result = result * 3 + (state === "focused" ? 2 : state === "open" ? 1 : 0);
    }
    return result;
  });
  measure(`windows/focus/${size}`, 200, () => {
    const last = mruWindowInstance(windows, focusOrder, { app: "session" });
    const exact = mruWindowInstance(windows, focusOrder, {
      app: "session",
      instanceKey: "instance-1",
    });
    if (!last || !exact) throw new Error("Missing window");
    return Number(last.id.slice(2)) * size + Number(exact.id.slice(2));
  });
}
