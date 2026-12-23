import type { FilesRootRef } from "../adapters/files-api";
import type { FileReference } from "./file-reference";

/** A tree row on its way to a composer. Lower case: browsers fold the type of a drag item. */
const FILE_REFERENCE_DRAG_TYPE = "application/x-compozy-file-reference";

/** What a tree row names; a folder's row path ends in `/`. */
export function treeRowReference(root: FilesRootRef, path: string): FileReference {
  return { root, path: path.replace(/\/$/, ""), directory: path.endsWith("/") };
}

/** Puts a file or folder of the tree on a drag. */
export function writeFileReferenceDrag(transfer: DataTransfer, reference: FileReference): void {
  transfer.effectAllowed = "copy";
  transfer.setData(FILE_REFERENCE_DRAG_TYPE, JSON.stringify(reference));
}

/** Whether a drag carries a file reference. Its content is readable only on the drop. */
export function hasFileReferenceDrag(types: readonly string[]): boolean {
  return types.includes(FILE_REFERENCE_DRAG_TYPE);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

function optionalString(value: unknown): value is string | undefined {
  return value === undefined || typeof value === "string";
}

function isFilesRoot(value: unknown): value is FilesRootRef {
  if (!isRecord(value) || typeof value.workspaceId !== "string") return false;
  if (!optionalString(value.computerId)) return false;
  return value.kind === "session"
    ? typeof value.sessionId === "string"
    : value.kind === "workspace" && optionalString(value.worktreeId);
}

/** The file or folder on a dropped drag; null for data that this app did not write. */
export function readFileReferenceDrag(transfer: DataTransfer): FileReference | null {
  let value: unknown;
  try {
    value = JSON.parse(transfer.getData(FILE_REFERENCE_DRAG_TYPE));
  } catch {
    return null;
  }
  if (!isRecord(value) || typeof value.path !== "string" || !isFilesRoot(value.root)) return null;
  return { root: value.root, path: value.path, directory: value.directory === true };
}
