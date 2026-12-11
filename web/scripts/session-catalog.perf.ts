// Copy this file unchanged to the same path on base and head. With dependencies installed,
// run from web/ on each revision with the same Bun version and locale:
// bun run scripts/session-catalog.perf.ts
import { annotatedThreadBranches } from "../src/systems/session/lib/session-annotated-fold";
import {
  mergeTogetherFlatRows,
  type TogetherFlatPageEntry,
} from "../src/systems/session/lib/session-list-together";
import type { SessionPayload } from "../src/systems/session/types";

function measure(name: string, iterations: number, run: () => number) {
  let checksum = 0;
  const batch = () => {
    const start = performance.now();
    for (let i = 0; i < iterations; i++) checksum += run();
    return (performance.now() - start) / iterations;
  };
  for (let i = 0; i < 3; i++) batch();
  const ms = Array.from({ length: 9 }, batch);
  const medianMs = [...ms].sort((a, b) => a - b)[4];
  console.log(JSON.stringify({ name, iterations, medianMs, ms, checksum }));
}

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
      const rows = mergeTogetherFlatRows(entries, sort);
      return rows.length;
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
