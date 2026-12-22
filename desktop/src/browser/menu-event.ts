const menuActions = ["copy", "paste", "select_all", "copy_image", "save_image", "inspect"] as const;
export type GuestMenuAction = (typeof menuActions)[number];

const targets = new Set<unknown>(["page", "link", "image", "selection", "field"]);

export function isGuestMenuAction(value: unknown): value is GuestMenuAction {
  return menuActions.some(action => action === value);
}

/** The data of a `context_menu` event, without its tab. */
export function validMenuEvent(value: Record<string, unknown>): boolean {
  return (
    typeof value.menu_id === "string" &&
    /^[a-zA-Z0-9-]{1,64}$/u.test(value.menu_id) &&
    Number.isFinite(value.x) &&
    Number.isFinite(value.y) &&
    targets.has(value.target) &&
    typeof value.selected === "boolean" &&
    [value.text, value.url, value.link_url].every(
      text => typeof text === "string" && text.length <= 8192
    ) &&
    Array.isArray(value.actions) &&
    value.actions.every(isGuestMenuAction)
  );
}
