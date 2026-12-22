/** A group's name in a list, on the tint of its tray in the strip: one look for one group. */
import type { CSSProperties } from "react";

import { groupColor, type PageGroup } from "./model";

export function GroupName({ group }: { group: PageGroup }) {
  return (
    <span
      className="block min-w-0 truncate rounded-xs bg-[color-mix(in_oklab,var(--group)_12%,transparent)] px-1.5 py-0.5 text-[color-mix(in_oklab,var(--group)_80%,var(--color-fg))]"
      style={{ "--group": groupColor(group) } as CSSProperties}
    >
      {group.name}
    </span>
  );
}
