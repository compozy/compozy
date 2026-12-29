/** Start a deferred browser write during the user gesture, before the text is ready. */
export async function writeClipboard(value: string | Promise<string>): Promise<boolean> {
  try {
    const clipboard = typeof navigator === "undefined" ? undefined : navigator.clipboard;
    if (
      typeof value !== "string" &&
      typeof clipboard?.write === "function" &&
      typeof ClipboardItem !== "undefined"
    ) {
      const blob = value.then(text => new Blob([text], { type: "text/plain" }));
      // A browser can refuse the write before it consumes the promised data.
      void blob.catch(() => undefined);
      await clipboard.write([new ClipboardItem({ "text/plain": blob })]);
    } else {
      const text = typeof value === "string" ? value : await value;
      if (!clipboard?.writeText) return false;
      await clipboard.writeText(text);
    }
    return true;
  } catch {
    return false;
  }
}
