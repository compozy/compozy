import { useMemo, useState } from "react";

import type {
  ComputerIconKind,
  ComputerPlatform,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import type { RemoteSessionRowEntry } from "@/systems/computers/mocks/remote-computers-fixtures-sessions";

export interface ProjectComputerGroup {
  key: string;
  project: string;
  computerName: string;
  isLocal: boolean;
  offline: boolean;
  iconKind: ComputerIconKind;
  platform: ComputerPlatform;
  rows: RemoteSessionRowEntry[];
}

function rowPriority(entry: RemoteSessionRowEntry): number {
  if (entry.computerOffline) return 3;
  if (entry.state === "attention") return 0;
  if (entry.state === "running") return 1;
  return 2;
}

function groupNeedsAttention(group: ProjectComputerGroup): boolean {
  return group.rows.some(row => !row.computerOffline && row.state === "attention");
}

export function useRemoteSessionsSidebar(
  sessions: readonly RemoteSessionRowEntry[],
  initialGroupBy: "none" | "project",
  localName = "This computer"
) {
  const [groupBy, setGroupBy] = useState<"none" | "project">(initialGroupBy);
  const [query, setQuery] = useState("");
  const [collapsedGroups, setCollapsedGroups] = useState<Record<string, boolean>>({});
  const [retryingIds, setRetryingIds] = useState<string[]>([]);
  const [loadedMoreIds, setLoadedMoreIds] = useState<string[]>([]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    const matched = q
      ? sessions.filter(item =>
          `${item.title} ${item.project} ${item.computerName} ${item.model}`
            .toLowerCase()
            .includes(q)
        )
      : [...sessions];
    return matched.sort((a, b) => rowPriority(a) - rowPriority(b));
  }, [sessions, query]);

  const groups = useMemo<ProjectComputerGroup[]>(() => {
    const map = new Map<string, ProjectComputerGroup>();
    for (const item of filtered) {
      const key = `${item.project}::${item.computerId}`;
      const existing = map.get(key);
      if (existing) {
        existing.rows.push(item);
      } else {
        map.set(key, {
          key,
          project: item.project,
          computerName: item.isLocal ? localName : item.computerName,
          isLocal: item.isLocal,
          offline: Boolean(item.computerOffline),
          iconKind: item.iconKind,
          platform: item.platform,
          rows: [item],
        });
      }
    }
    return [...map.values()].sort((a, b) => {
      const aAttn = groupNeedsAttention(a);
      const bAttn = groupNeedsAttention(b);
      if (aAttn !== bAttn) return aAttn ? -1 : 1;
      const proj = a.project.localeCompare(b.project);
      if (proj !== 0) return proj;
      if (a.isLocal !== b.isLocal) return a.isLocal ? -1 : 1;
      return a.computerName.localeCompare(b.computerName);
    });
  }, [filtered, localName]);

  const totals = useMemo(() => {
    let working = 0;
    let needsYou = 0;
    for (const row of filtered) {
      if (row.computerOffline) continue;
      if (row.state === "running") working += 1;
      if (row.state === "attention") needsYou += 1;
    }
    return {
      working,
      needsYou,
      idle: 0,
    };
  }, [filtered]);

  const loadedMoreSet = useMemo(() => new Set(loadedMoreIds), [loadedMoreIds]);
  const retryingSet = useMemo(() => new Set(retryingIds), [retryingIds]);

  return {
    groupBy,
    setGroupBy,
    query,
    setQuery,
    collapsedGroups,
    setCollapsedGroups,
    setRetryingIds,
    setLoadedMoreIds,
    loadedMoreSet,
    retryingSet,
    filtered,
    groups,
    totals,
  };
}
