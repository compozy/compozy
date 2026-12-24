/**
 * A choice item in the session list's menus (View options, the fold menu): choices read quieter
 * than the chosen one, and the check and the ink mark it together.
 */
export const SESSION_MENU_CHOICE_ITEM =
  "text-muted-foreground *:[svg]:text-subtle focus:*:[svg]:text-fg data-checked:font-medium data-checked:text-fg data-checked:*:[svg]:text-fg";

/** Sections read as blocks: the rule is the line token, not the softer one between rows. */
export const SECTION_DIVIDER = "my-1.5 bg-line";
