/**
 * Stops the browser from opening a file that misses every drop target. That replaces the page, and
 * takes the drafts and the staged files of the app with it. A target that takes the file already
 * prevented the default; a file input keeps its own.
 */
export function installFileDropGuard(): () => void {
  const refuse = (event: DragEvent) => {
    const { dataTransfer, target } = event;
    if (event.defaultPrevented || !dataTransfer?.types.includes("Files")) return;
    if (target instanceof HTMLInputElement && target.type === "file") return;
    event.preventDefault();
    dataTransfer.dropEffect = "none";
  };
  window.addEventListener("dragover", refuse);
  window.addEventListener("drop", refuse);
  return () => {
    window.removeEventListener("dragover", refuse);
    window.removeEventListener("drop", refuse);
  };
}
