import { createContext, use, useState } from "react";
import type { SessionListShelf } from "@/systems/session/lib/session-list-shelf";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import {
  catalogsFor,
  sessionsFor,
  machines,
} from "@/systems/session/mocks/session-labels.fixtures";
import {
  facets,
  flatten,
  trees,
  toggle,
  type Books,
  type Entry,
  type Filters,
  type Label,
  type Machine,
  type Owner,
  type Scope,
  type Screen,
} from "../model";

export interface Move {
  id: string;
  group: string;
  label?: Label;
  create?: boolean;
  sourceId?: string;
}
export type Request = { kind: "move" | "transfer" | "new"; id: string };
export interface Notice {
  text: string;
  retry?: () => void;
  action?: string;
}
interface State {
  scenario: string;
  screen: Screen;
  back: "list" | "kanban";
  books: Books;
  rows: Entry[];
  scope: Scope;
  owner: Owner;
  together: boolean;
  offline: boolean;
  viewer: boolean;
  current: string;
  query: string;
  project: string;
  shelf: SessionListShelf;
  picks: string[];
  fromMark?: boolean;
  selected: string[];
  filters: Filters;
  sort: string;
  groupBy: string;
  columns: string;
  lanes: string;
  showChildren: boolean;
  expanded: string[];
  openRosters: string[];
  hiddenContext: string[];
  folded: string[];
  notice?: Notice;
  request?: Request;
  pending?: Move;
  confirm?: Move;
  focusSession: boolean;
  loading: boolean;
  failed: boolean;
}
function preset(screen: Screen, scenario: string, viewer: boolean): State {
  const all = [
    "populated",
    "pinned-family",
    "together",
    "separate",
    "offline",
    "create-remote",
    "partial-move",
    "permission",
    "shared-filter",
    "status",
    "remote",
  ].includes(scenario);
  const owner = ["remote", "offline"].includes(scenario) ? "omarchy" : "local";
  const filters: Filters = [];
  if (["combined", "no-results"].includes(scenario))
    filters.push({
      field: "local-area",
      id: "area",
      operator: "is",
      values: ["local-web", "local-api"],
    });
  if (["combined", "path", "loading", "no-results"].includes(scenario))
    filters.push({ field: "", id: "release", operator: "is", values: ["local-release"] });
  if (scenario === "shared-filter")
    filters.push({
      field: "local-priority",
      id: "priority",
      operator: "is",
      values: ["local-urgent"],
    });
  if (scenario === "no-results")
    filters.push({ field: "local-priority", id: "priority", operator: "is", values: ["missing"] });
  const bulk = ["bulk", "bulk-failure"].includes(scenario);
  const selected = bulk && !viewer ? ["login", "forms", "docs"] : [];
  const books = catalogsFor(scenario);
  const rows = sessionsFor(scenario);
  const normal = books.local.labels.find(l => l.name === "Normal");
  const remoteMove: Move = { id: "cache", group: "omarchy-priority", label: normal, create: true };
  return {
    scenario,
    screen,
    back: screen === "kanban" ? "kanban" : "list",
    books,
    rows,
    scope: all ? "all" : "local",
    owner,
    together: screen === "kanban" ? scenario !== "separate" : scenario === "shared-filter",
    offline: scenario === "offline",
    viewer: viewer || scenario === "permission",
    current: "login",
    query: scenario === "path" ? "Check tokens" : "",
    project: "",
    shelf: "active",
    selected,
    picks: bulk
      ? selected
      : !viewer && ["picker", "first-label", "create-failure"].includes(scenario)
        ? ["login"]
        : [],
    filters,
    sort: scenario === "grouped" ? "local-priority" : "created",
    groupBy: scenario === "grouped" ? "local-priority" : "none",
    columns: scenario === "status" || screen !== "kanban" ? "status" : "local-priority",
    lanes: "none",
    showChildren: false,
    expanded: ["expanded", "path", "pinned-family", "bulk", "bulk-failure"].includes(scenario)
      ? ["login", "forms"]
      : [],
    hiddenContext: [],
    openRosters: [],
    folded: [],
    focusSession: false,
    loading: scenario === "loading",
    failed: scenario === "failed",
    confirm: !viewer && scenario === "create-remote" ? remoteMove : undefined,
    pending:
      !viewer && scenario === "partial-move"
        ? remoteMove
        : !viewer && scenario === "rollback"
          ? {
              id: "login",
              group: "local-priority",
              label: books.local.labels.find(l => l.id === "local-high"),
            }
          : undefined,
  };
}
export function useWorkbench(screen: Screen, scenario: string, viewer: boolean) {
  const [s, set] = useState(() => preset(screen, scenario, viewer));
  function patch(next: Partial<State>) {
    set(prev => ({ ...prev, ...next }));
  }
  const hosts = s.scope === "all" ? machines : [s.scope];
  const hostSet = new Set(hosts);
  const rows = s.rows.filter(row => hostSet.has(row.computer));
  const groups = facets(s.books, hosts);
  const board = s.screen === "kanban";
  const result = trees(rows, groups, s.filters, s.query, s.shelf, board, s.project);
  const visible = flatten([...result.pinned, ...result.standard]);
  const canEdit = (host: Machine) => !s.viewer && !(host === "omarchy" && s.offline);
  const pickSet = new Set(s.picks);
  const selectedSet = new Set(s.selected);
  const visibleDirectIds = new Set<string>();
  for (const node of visible) {
    if (!node.context) visibleDirectIds.add(node.row.id);
  }
  const targets = s.rows.filter(
    r => pickSet.has(r.id) && canEdit(r.computer) && !r.parent && visibleDirectIds.has(r.id)
  );
  const eligible = s.rows.filter(
    r => selectedSet.has(r.id) && canEdit(r.computer) && !r.parent && visibleDirectIds.has(r.id)
  );
  const current = s.rows.find(r => r.id === s.current) ?? s.rows[0]!;
  function changeScope(scope: Scope) {
    const newGroups = facets(s.books, scope === "all" ? machines : [scope]);
    const translate = (id: string, otherwise: string) => {
      const source = groups.find(g => new Set(Object.values(g.groups)).has(id));
      if (!source) return otherwise;
      return (
        newGroups.find(
          g => g.group.name === source.group.name && g.group.mode === source.group.mode
        )?.group.id ?? otherwise
      );
    };
    const currentId =
      scope === "all" || current.computer === scope
        ? current.id
        : (s.rows.find(r => r.computer === scope)?.id ?? current.id);
    patch({
      scope,
      current: currentId,
      picks: [],
      selected: [],
      filters: [],
      project: "",
      query: "",
      columns: translate(s.columns, "status"),
      sort: translate(s.sort, groups.some(g => g.group.id === s.sort) ? "created" : s.sort),
      groupBy: translate(
        s.groupBy,
        groups.some(g => g.group.id === s.groupBy) ? "none" : s.groupBy
      ),
      lanes: translate(s.lanes, groups.some(g => g.group.id === s.lanes) ? "none" : s.lanes),
    });
  }
  function open(id: string) {
    const path = new Set<string>();
    const rowsById = new Map(s.rows.map(row => [row.id, row]));
    let entry = rowsById.get(id);
    const shelf = entry?.shelf;
    const rosterParent = entry?.roster ? entry.parent : undefined;
    while (entry?.parent && !path.has(entry.parent)) {
      const parent = entry.parent;
      path.add(parent);
      entry = rowsById.get(parent);
    }
    patch({
      screen: "list",
      current: id,
      shelf: board && shelf ? shelf : s.shelf,
      expanded: [...new Set([...s.expanded, ...path])],
      openRosters: [
        ...s.openRosters.filter(key => !path.has(key)),
        ...(rosterParent ? [rosterParent] : []),
      ],
      hiddenContext: s.hiddenContext.filter(key => !path.has(key)),
      focusSession: true,
      selected: [],
      picks: [],
      request: undefined,
    });
  }
  function settings(owner: Owner) {
    patch({
      screen: "settings",
      back: board ? "kanban" : "list",
      owner,
      picks: [],
      selected: [],
      notice: undefined,
    });
  }
  function branch(id: string, context: boolean) {
    return context
      ? {
          expanded: !s.hiddenContext.includes(id),
          toggle: () => patch({ hiddenContext: toggle(s.hiddenContext, id) }),
        }
      : {
          expanded: s.expanded.includes(id),
          toggle: () => patch({ expanded: toggle(s.expanded, id) }),
        };
  }
  function clear() {
    patch({ filters: [], query: "", project: "", selected: [] });
  }
  function update(row: Entry, changes: Partial<Entry>) {
    patch({ rows: s.rows.map(r => (r.id === row.id ? { ...r, ...changes } : r)) });
  }
  const keys = new Set<string>();
  for (const row of s.rows) {
    if (selectedSet.has(row.id)) keys.add(sessionRowKeyFor(row.session));
  }
  const idFor = (key: string) => s.rows.find(r => sessionRowKeyFor(r.session) === key)?.id ?? key;
  const selection = {
    mode: s.selected.length > 0,
    selectedIds: keys,
    toggle: (key: string) => patch({ selected: toggle(s.selected, idFor(key)) }),
    selectOnly: (key: string) => patch({ selected: [idFor(key)] }),
    toggleRange: (key: string) => {
      const allowed = new Set<string>();
      for (const n of visible) {
        if (!n.context && !n.row.roster && (!board || !n.row.parent) && canEdit(n.row.computer)) {
          allowed.add(n.row.id);
        }
      }
      const buttons = document.querySelectorAll<HTMLElement>(
        board ? "[data-label-card] button[data-session-id]" : "[data-slot=session-row-target]"
      );
      const ids = Array.from(buttons, button => button.dataset.sessionId ?? "").filter(id =>
        allowed.has(id)
      );
      const a = ids.indexOf(s.selected.at(-1) ?? ""),
        b = ids.indexOf(idFor(key));
      patch({
        selected:
          a < 0 || b < 0
            ? [idFor(key)]
            : [...new Set([...s.selected, ...ids.slice(Math.min(a, b), Math.max(a, b) + 1)])],
      });
    },
  };
  return {
    s,
    set,
    patch,
    groups,
    hosts,
    rows,
    visible,
    ...result,
    board,
    current,
    targets,
    eligible,
    selection,
    branch,
    canEdit,
    changeScope,
    open,
    settings,
    clear,
    update,
  };
}
export type Workbench = ReturnType<typeof useWorkbench>;
export const WorkbenchContext = createContext<Workbench | null>(null);
export function useLabels() {
  const value = use(WorkbenchContext);
  if (!value) throw new Error("Session labels require a workbench.");
  return value;
}
