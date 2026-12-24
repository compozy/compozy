import { FolderOpen } from "@compozy/ui/icons";

import type { TeamKeptFolder } from "../../../lib/team-run/types";

/** Working copies that hold work without a merge, and why each one stays. */
export function KeptFolders({ folders }: { folders: readonly TeamKeptFolder[] }) {
  return (
    <ul className="m-0 flex list-none flex-col gap-1 p-3" data-testid="team-kept">
      {folders.map(folder => (
        <li className="flex items-start gap-3 px-1 py-1" key={`${folder.member}:${folder.path}`}>
          <FolderOpen aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-subtle" />
          <span className="flex min-w-0 flex-1 flex-col gap-0.5">
            <span className="text-small-body wrap-anywhere text-fg">{folder.member}</span>
            {folder.reason ? (
              <span className="text-meta wrap-anywhere text-muted-foreground">{folder.reason}</span>
            ) : null}
            <span className="text-meta wrap-anywhere text-subtle select-all">{folder.path}</span>
          </span>
        </li>
      ))}
    </ul>
  );
}
