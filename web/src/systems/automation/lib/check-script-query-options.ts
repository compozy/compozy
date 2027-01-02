import { queryOptions } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
// The leaf module: the public barrel of Files loads the desktop, which loads this system.
import {
  filesErrorCode,
  listFileEntries,
  readFileContent,
} from "@/systems/files/adapters/files-api";

import { scriptDigest } from "./automation-script-digest";
import { automationKeys } from "./query-keys";

// Apart from `query-options.ts`: the shell loads that module, and only the editor reads a script.

const DEFAULT_STALE_TIME = 15_000;

/** Where a project keeps the scripts of its checks. */
export const PROJECT_CHECK_SCRIPTS = ".compozy/automation/prechecks";

/** The names of the check scripts of a project. A project without the folder has none. */
export function projectCheckScriptsOptions(
  workspaceId: string,
  computerId: ComputerId = LOCAL_COMPUTER_ID,
  enabled = true
) {
  return queryOptions({
    queryKey: automationKeys.forComputer(computerId).projectCheckScripts(workspaceId),
    queryFn: async ({ signal }) => {
      const root = { kind: "workspace", workspaceId, computerId } as const;
      try {
        const listing = await listFileEntries(
          root,
          PROJECT_CHECK_SCRIPTS,
          { showIgnored: true },
          signal
        );
        return listing.entries.flatMap(entry => (entry.kind === "file" ? [entry.name] : []));
      } catch (error) {
        if (filesErrorCode(error) === "file_not_found") return [];
        throw error;
      }
    },
    staleTime: DEFAULT_STALE_TIME,
    retry: false,
    enabled: enabled && workspaceId !== "",
  });
}

/** The current digest of a check script of a project, so a change after its approval shows. */
export function projectCheckScriptOptions(
  workspaceId: string,
  name: string,
  computerId: ComputerId = LOCAL_COMPUTER_ID,
  enabled = true
) {
  return queryOptions({
    queryKey: automationKeys.forComputer(computerId).projectCheckScript(workspaceId, name),
    queryFn: async ({ signal }) => {
      const root = { kind: "workspace", workspaceId, computerId } as const;
      const path = `${PROJECT_CHECK_SCRIPTS}/${name}`;
      return scriptDigest(await readFileContent(root, path, { reveal: false }, signal));
    },
    staleTime: DEFAULT_STALE_TIME,
    retry: false,
    enabled: enabled && workspaceId !== "" && name !== "",
  });
}
