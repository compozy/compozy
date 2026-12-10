import type { PanelAction, PanelBlock } from "../types";

/** A titled form or composer opens as a row dialog; every other detail block shows inline. */
function isInlineDetail(block: PanelBlock): boolean {
  return !block.title || (block.type !== "form" && block.type !== "composer");
}

/** A row's detail blocks: the inline ones, and the dialogs that the row menu opens. */
export function panelRowDetail(
  detail: readonly PanelBlock[] | undefined,
  deleted: boolean
): { details: PanelBlock[]; dialogs: PanelBlock[] } {
  const blocks = detail ?? [];
  const details = blocks.filter(isInlineDetail);
  if (deleted) return { details, dialogs: [] };
  return { details, dialogs: blocks.filter(block => !isInlineDetail(block) && block.id) };
}

/** With row dialogs every action goes to the menu; else the first action is a button. */
export function panelRowActionSlots(
  actions: readonly PanelAction[],
  dialogs: readonly PanelBlock[]
): { primary: PanelAction | undefined; menuItems: readonly PanelAction[] } {
  if (dialogs.length > 0) return { primary: undefined, menuItems: actions };
  const [primary, ...overflow] = actions;
  return { primary, menuItems: overflow };
}
