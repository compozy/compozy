import type { FilesRootRef } from "../adapters/files-api";
import { pathName } from "./file-path";
import { rawDownloadUrl } from "./file-preview";

/** Saves a root-relative file from a menu, where the item cannot be a link itself. */
export function downloadFile(root: FilesRootRef, path: string): void {
  const link = document.createElement("a");
  link.href = rawDownloadUrl(root, path);
  link.download = pathName(path);
  document.body.append(link);
  link.click();
  link.remove();
}
