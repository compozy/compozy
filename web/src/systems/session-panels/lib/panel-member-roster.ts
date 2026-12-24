import type { PanelBlock, PanelRow } from "../types";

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

/** The number of members in each group, in the order of the program. */
export function rosterCounts(cells: readonly PanelMemberCell[]): [string, number][] {
  const counts = new Map<string, number>();
  for (const { group } of cells) counts.set(group, (counts.get(group) ?? 0) + 1);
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
