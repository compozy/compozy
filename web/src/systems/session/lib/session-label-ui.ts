import type { SessionLabelGroupPayload, SessionLabelPayload } from "./session-labels-types";

/** Shared styling class for selectable label rows in the picker and filter panels. */
export const LABEL_OPTION_ROW_CLASS =
  "flex min-h-9 cursor-pointer items-center gap-2.5 rounded-md px-2 text-small-body hover:bg-surface-2 focus-within:bg-surface-2";

/** Orders assigned labels in catalog order (groups by position, then standalone). */
export function orderAssignedLabels(
  labels: readonly SessionLabelPayload[] | undefined,
  groups: readonly SessionLabelGroupPayload[] = []
): SessionLabelPayload[] {
  if (!labels || labels.length === 0) return [];
  const groupPos = new Map(groups.map(group => [group.id, group.position]));
  return [...labels].sort((left, right) => {
    const leftStandalone = left.group_id === null ? 1 : 0;
    const rightStandalone = right.group_id === null ? 1 : 0;
    if (leftStandalone !== rightStandalone) return leftStandalone - rightStandalone;
    const lg =
      left.group_id !== null ? (groupPos.get(left.group_id) ?? Number.MAX_SAFE_INTEGER) : 0;
    const rg =
      right.group_id !== null ? (groupPos.get(right.group_id) ?? Number.MAX_SAFE_INTEGER) : 0;
    if (lg !== rg) return lg - rg;
    return (
      Number(left.archived) - Number(right.archived) ||
      left.position - right.position ||
      left.id.localeCompare(right.id)
    );
  });
}
