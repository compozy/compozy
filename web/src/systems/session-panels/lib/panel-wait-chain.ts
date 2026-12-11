import type { PanelBlock, PanelRow } from "@/systems/session-panels/types";

function detail(row: PanelRow, part: string) {
  return row.detail?.find(
    block => block.type === "text" && block.id === `wait-${part}-${row.title}`
  );
}

function mentions(block: PanelBlock | undefined) {
  return [
    ...new Set(
      block?.spans?.flatMap(span => (span.type === "mention" && span.name ? [span.name] : []))
    ),
  ];
}

export interface WaitReport {
  name: string;
  sessionId: string;
  targets: string[];
  cycle: string[];
  source: NonNullable<PanelBlock["spans"]>;
  time?: string;
}

/** Legacy and reduced frames keep their original list, including any available detail. */
export function waitReports(block: PanelBlock): WaitReport[] | null {
  if (block.id !== "waiting-chain") return null;
  const reports: WaitReport[] = [];
  const seen = new Set<string>();
  for (const group of block.groups ?? []) {
    for (const row of group.rows) {
      const name = row.title;
      const targets = mentions(detail(row, "targets"));
      if (!row.session_id || row.id !== `waiting-${name}` || seen.has(name) || !targets.length)
        return null;
      seen.add(name);
      reports.push({
        name,
        sessionId: row.session_id,
        targets,
        cycle: mentions(detail(row, "cycle")),
        source: detail(row, "report")?.spans ?? [],
        time: detail(row, "time")?.text,
      });
    }
  }
  return reports.length ? reports : null;
}

export function waitMap(reports: readonly WaitReport[]) {
  const outgoing = new Map(reports.map(report => [report.name, report]));
  const incoming = new Map<string, string[]>();
  for (const report of reports) {
    for (const target of report.targets) {
      const waiters = incoming.get(target) ?? [];
      waiters.push(report.name);
      incoming.set(target, waiters);
    }
  }
  return { outgoing, incoming };
}

/** Count each person once when paths converge or a cycle leads back to the starting member. */
export function indirectWaiters(incoming: ReadonlyMap<string, string[]>, member: string) {
  const direct = incoming.get(member) ?? [];
  const visited = new Set([member, ...direct]);
  const pending = [...direct];
  const initial = visited.size;
  for (const name of pending) {
    for (const next of incoming.get(name) ?? []) {
      if (visited.has(next)) continue;
      visited.add(next);
      pending.push(next);
    }
  }
  return visited.size - initial;
}
