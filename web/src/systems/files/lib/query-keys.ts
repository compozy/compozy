import { computerQueryKey, LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import type { FileSearchParams, FilesRootRef } from "../adapters/files-api";

function rootKey(root: FilesRootRef): readonly string[] {
  return root.kind === "session"
    ? ["session", root.workspaceId, root.sessionId]
    : ["workspace", root.workspaceId, root.worktreeId ?? ""];
}

export const filesKeys = {
  all: computerQueryKey(LOCAL_COMPUTER_ID, "files"),
  openTargets: () => [...filesKeys.all, "desktop-open-targets"] as const,
  root: (root: FilesRootRef) =>
    [...computerQueryKey(root.computerId, "files"), ...rootKey(root)] as const,
  entriesRoot: (root: FilesRootRef) => [...filesKeys.root(root), "entries"] as const,
  entries: (root: FilesRootRef, path: string, showIgnored: boolean) =>
    [...filesKeys.entriesRoot(root), showIgnored ? "all" : "visible", path] as const,
  contentRoot: (root: FilesRootRef) => [...filesKeys.root(root), "content"] as const,
  content: (root: FilesRootRef, path: string, reveal: boolean) =>
    [...filesKeys.contentRoot(root), path, reveal ? "revealed" : "gated"] as const,
  previewRoot: (root: FilesRootRef) => [...filesKeys.root(root), "preview"] as const,
  preview: (root: FilesRootRef, path: string, version: string, refreshes: number) =>
    [...filesKeys.previewRoot(root), path, version, refreshes] as const,
  findRoot: (root: FilesRootRef) => [...filesKeys.root(root), "find"] as const,
  find: (root: FilesRootRef, q: string) => [...filesKeys.findRoot(root), q] as const,
  searchRoot: (root: FilesRootRef) => [...filesKeys.root(root), "search"] as const,
  search: (root: FilesRootRef, params: FileSearchParams) =>
    [...filesKeys.searchRoot(root), params] as const,
};
