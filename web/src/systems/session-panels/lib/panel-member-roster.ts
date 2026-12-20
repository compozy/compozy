import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/panels";
import type { PanelBlock, PanelRow } from "../types";

export const PREVIOUS_MEMBERS = "Previous members";

export function memberGroupLabel(title: string, locale: Locale) {
  if (title === PREVIOUS_MEMBERS) return m.panels_previous_members({}, { locale });
  if (title === "Stuck") return m.panels_stuck({}, { locale });
  if (title === "Failed and stuck") return m.panels_failed_and_stuck({}, { locale });
  return title;
}

export function memberGroupKey(title: string): string {
  return title === "Failed and stuck" || title === "Stuck" ? "Failed" : title;
}

/** A `list` block that asks for the roster presentation (list and grid views). */
export function isRosterList(block: PanelBlock): boolean {
  return block.type === "list" && Boolean(block.id) && block.roster === true;
}

/** The host draws a tab as a roster when one of its lists sets the `roster` hint. */
export function hasRosterList(blocks: readonly PanelBlock[]): boolean {
  return blocks.some(isRosterList);
}

export interface PanelMemberCell {
  row: PanelRow;
  group: string;
  blockId: string;
}

export function memberCells(blocks: readonly PanelBlock[]): PanelMemberCell[] {
  return blocks.flatMap(block =>
    (block.groups ?? []).flatMap(group =>
      group.rows.flatMap(row =>
        [row, ...(row.children ?? [])].map(member => ({
          row: member,
          group: group.title,
          blockId: block.id ?? "",
        }))
      )
    )
  );
}

export function rosterCounts(cells: readonly PanelMemberCell[]): [string, number][] {
  const counts = new Map<string, number>();
  for (const { group } of cells) {
    if (group !== "Lead") counts.set(group, (counts.get(group) ?? 0) + 1);
  }
  return [...counts];
}

/** Find the nearest cell in the adjacent visual row, including a different band. */
export function verticalMemberCell(
  cells: readonly HTMLButtonElement[],
  current: HTMLButtonElement,
  direction: number
): HTMLButtonElement | undefined {
  const origin = current.getBoundingClientRect();
  const center = origin.left + origin.width / 2;
  const tolerance = 5;
  let closestRow = Number.POSITIVE_INFINITY;
  let closestColumn = Number.POSITIVE_INFINITY;
  let next: HTMLButtonElement | undefined;
  for (const cell of cells) {
    const rect = cell.getBoundingClientRect();
    const y = (rect.top - origin.top) * direction;
    if (y <= tolerance || y > closestRow + tolerance) continue;
    const x = Math.abs(rect.left + rect.width / 2 - center);
    if (y < closestRow - tolerance || x < closestColumn) {
      next = cell;
      closestRow = y;
      closestColumn = x;
    }
  }
  return next;
}

/** The panel host supplies the hung badge, which the extension's catalog does not carry. */
export function groupStuckMembers(block: PanelBlock, hung: ReadonlySet<string>): PanelBlock {
  if (hung.size === 0) return block;
  const groups = block.groups ?? [];
  const stuck: PanelRow[] = [];
  const isStuck = (row: PanelRow) => Boolean(row.session_id && hung.has(row.session_id));
  const updated = groups.flatMap(group => {
    if (group.title === "Lead" || group.title === PREVIOUS_MEMBERS) return [group];
    const rows: PanelRow[] = [];
    for (const row of group.rows) {
      const children = row.children ?? [];
      if (isStuck(row)) {
        stuck.push({ ...row, children: children.filter(isStuck) });
        rows.push(...children.filter(child => !isStuck(child)));
      } else {
        stuck.push(...children.filter(isStuck));
        rows.push({ ...row, children: children.filter(child => !isStuck(child)) });
      }
    }
    return rows.length ? [{ ...group, rows, count: rosterRowCount(rows) }] : [];
  });
  if (stuck.length === 0) return block;
  const failure = updated.find(
    group =>
      group.title === "Failed" || group.title === "Failed and stuck" || group.title === "Stuck"
  );
  if (failure) {
    return {
      ...block,
      groups: updated.map(group =>
        group === failure
          ? {
              ...group,
              title: group.title === "Stuck" ? group.title : "Failed and stuck",
              count: group.count + rosterRowCount(stuck),
              rows: [...group.rows, ...stuck],
            }
          : group
      ),
    };
  }
  const index = updated.findIndex(group => group.title !== "Lead" && group.title !== "Needs you");
  updated.splice(index === -1 ? updated.length : index, 0, {
    title: "Stuck",
    count: rosterRowCount(stuck),
    rows: stuck,
  });
  return { ...block, groups: updated };
}

function rosterRowCount(rows: readonly PanelRow[]): number {
  return rows.reduce((total, row) => total + 1 + (row.children?.length ?? 0), 0);
}
