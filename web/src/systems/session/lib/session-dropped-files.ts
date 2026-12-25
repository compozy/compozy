/** What a drop from the file manager brings to a composer. */
export interface DroppedFiles {
  files: File[];
  /** Folders have no bytes to attach. Null when the browser gives no `File` for one. */
  folders: (File | null)[];
}

/**
 * Tells the files of a drop from its folders. A folder looks like an empty file in
 * `transfer.files`; only the entry of its item says what it is. The browser empties the items when
 * the drop handler returns, so call this before the first `await`.
 */
export function readDroppedFiles(transfer: DataTransfer): DroppedFiles {
  const dropped: DroppedFiles = { files: [], folders: [] };
  for (const item of Array.from(transfer.items ?? [])) {
    if (item.kind !== "file") continue;
    const file = item.getAsFile();
    if (item.webkitGetAsEntry()?.isDirectory) dropped.folders.push(file);
    else if (file) dropped.files.push(file);
  }
  if (dropped.files.length === 0 && dropped.folders.length === 0) {
    dropped.files = Array.from(transfer.files);
  }
  return dropped;
}
