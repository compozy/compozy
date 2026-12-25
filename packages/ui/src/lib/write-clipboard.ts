/** Puts text on the clipboard. False when the host has no clipboard or refuses the write. */
export async function writeClipboard(value: string): Promise<boolean> {
  if (typeof navigator === "undefined") {
    return false;
  }

  try {
    const clipboard = navigator.clipboard;
    if (!clipboard || typeof clipboard.writeText !== "function") {
      return false;
    }
    await clipboard.writeText(value);
    return true;
  } catch {
    return false;
  }
}
