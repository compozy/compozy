type FindKey = Pick<KeyboardEvent, "key" | "code" | "metaKey" | "ctrlKey" | "shiftKey" | "altKey">;

/**
 * The step that ⌘G (next match) or ⇧⌘G (previous match) asks of a find bar, with Ctrl off Apple.
 * It is `null` for each other key. A layout that prints no Latin letter goes by the physical key.
 */
export function findStepOf(event: FindKey): 1 | -1 | null {
  if (event.altKey || event.metaKey === event.ctrlKey) return null;
  const isG = /^[a-z]$/i.test(event.key) ? event.key.toLowerCase() === "g" : event.code === "KeyG";
  if (!isG) return null;
  return event.shiftKey ? -1 : 1;
}
