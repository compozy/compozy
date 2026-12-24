import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { cn } from "@compozy/ui";
import {
  Eye,
  FileText,
  Hammer,
  Layers,
  ListChecks,
  Network,
  Palette,
  Search,
  Smartphone,
  type LucideIcon,
} from "@compozy/ui/icons";

import { groupColor, groupOf, LEAD_GROUP_ID } from "../../../lib/team-run/identity";
import type { TeamGroupKind, TeamRun } from "../../../lib/team-run/types";

const KIND_ICON: Record<TeamGroupKind, LucideIcon> = {
  research: Search,
  build: Hammer,
  review: Eye,
  check: ListChecks,
  docs: FileText,
  design: Palette,
  mobile: Smartphone,
  other: Layers,
};

export interface GroupMarkProps {
  run: Pick<TeamRun, "groups">;
  /** `LEAD_GROUP_ID` for the lead. */
  groupId: string | undefined;
  size?: "sm" | "md";
  className?: string;
}

/** The tile of a group: its color, with an icon for the kind of work. The title stands beside it. */
export function GroupMark({ run, groupId, size = "sm", className }: GroupMarkProps) {
  const lead = groupId === LEAD_GROUP_ID;
  const Icon = lead ? Network : KIND_ICON[groupOf(run, groupId)?.kind ?? "other"];
  const color = groupColor(run, groupId);
  return (
    <span
      aria-hidden="true"
      className={cn(
        "grid shrink-0 place-items-center",
        size === "md" ? "size-8 rounded-md" : "size-5 rounded-sm",
        className
      )}
      style={{ color, background: `color-mix(in srgb, ${color} 16%, transparent)` }}
    >
      <Icon className={size === "md" ? "size-4" : "size-3"} />
    </span>
  );
}

export interface GroupLegendProps {
  run: Pick<TeamRun, "groups">;
  className?: string;
}

/** Names the colors of a chart that draws one color for each group. */
export function GroupLegend({ run, className }: GroupLegendProps) {
  const locale = useLocale();
  const lead = { id: LEAD_GROUP_ID, title: m.swarm_overview_lead({}, { locale }) };
  return (
    <ul
      aria-label={m.swarm_overview_colors({}, { locale })}
      className={cn(
        "m-0 flex list-none flex-wrap gap-x-4 gap-y-1.5 p-0 text-meta text-muted-foreground",
        className
      )}
    >
      {[lead, ...run.groups].map(group => (
        <li className="flex items-center gap-1.5" key={group.id}>
          <span
            aria-hidden="true"
            className="size-2 rounded-xs"
            style={{ background: groupColor(run, group.id) }}
          />
          {group.title}
        </li>
      ))}
    </ul>
  );
}
