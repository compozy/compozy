import type { QueryClient } from "@tanstack/react-query";

import { normalizeComputerId } from "@/lib/computer-scope";
import {
  absolutePath,
  lineReferenceText,
  loadRootPaths,
  pathBelow,
  type FileReference,
} from "@/systems/files";

import { readFilePathResolutionBase, type SessionScope } from "./file-path-resolution-base";
import { pathMentionToken } from "./path-mention-token";

/** The folder that the daemon resolves a session's mentions against; undefined when unknown. */
async function mentionFolder(queryClient: QueryClient, scope: SessionScope) {
  const { base, worktreeId } = await readFilePathResolutionBase(queryClient, scope);
  return base.workingDir || (worktreeId === null ? base.workspaceRoot : base.worktreePath);
}

/**
 * The text that names a file, a folder or lines of a file in a session's composer. Inside the
 * session's own folder a file is a mention. A file of another worktree or project is its absolute
 * path in plain text: a mention there would name a different file, or none.
 */
export async function sessionFileReferenceText(
  queryClient: QueryClient,
  scope: SessionScope,
  { root, path, external, directory, lines }: FileReference
): Promise<string> {
  const { base } = await loadRootPaths(queryClient, root);
  const absolute = external ? path : absolutePath(base, path);
  const sameComputer =
    normalizeComputerId(root.computerId) === normalizeComputerId(scope.computerId);
  const folder = sameComputer ? await mentionFolder(queryClient, scope) : undefined;
  const relative = folder ? pathBelow(folder, absolute) : null;
  if (lines) return lineReferenceText(relative ?? absolute, lines);
  if (relative === null) return absolute;
  return pathMentionToken(directory ? `${relative}/` : relative);
}
