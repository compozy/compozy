import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import {
  Clock,
  ListPlus,
  Target,
  TriangleAlert,
  Users,
  Wrench,
  type LucideIcon,
} from "@compozy/ui/icons";
import { Eyebrow, StateGlyph, cn } from "@compozy/ui";
import type { SessionActivityView } from "../lib/session-activity-view";
import { SessionInspectorSection } from "./session-inspector-section";

export type { SessionActivityView } from "../lib/session-activity-view";

/** The status sentence leads with its headline ("Working for 49m 20s") before the first separator. */
function splitLead(text: string): { lead: string; rest: string } {
  const index = text.indexOf(" · ");
  return index === -1
    ? { lead: text, rest: "" }
    : { lead: text.slice(0, index), rest: text.slice(index) };
}

interface ActivityRow {
  key: string;
  text?: string;
  lead?: boolean;
  /** Absent on the status row, which leads with the state glyph. */
  Icon?: LucideIcon;
}

export function SessionActivitySection({ activity = {} }: { activity?: SessionActivityView }) {
  const locale = useLocale();

  const counts = [activity.tools, activity.thoughts].filter(Boolean).join(" · ");
  const working = activity.status?.startsWith(m.transcript_working({}, { locale })) ?? false;
  const candidates: ActivityRow[] = [
    { key: "status", text: activity.status, lead: true },
    { key: "total-work", text: activity.totalWork, Icon: Clock },
    { key: "agents", text: activity.agents, Icon: Users },
    { key: "counts", text: counts, Icon: Wrench },
    { key: "queued", text: activity.queued, Icon: ListPlus },
    { key: "goal", text: activity.goal, Icon: Target },
    { key: "warning", text: activity.warning, Icon: TriangleAlert },
  ];
  const rows = candidates.filter((row): row is ActivityRow & { text: string } => !!row.text);
  // A signal that is absent has no row; with no signal at all the section keeps its slot but draws nothing.
  return (
    <SessionInspectorSection data-testid="session-context-activity" hidden={rows.length === 0}>
      <Eyebrow>{m.transcript_activity({}, { locale })}</Eyebrow>
      {rows.length > 0 ? (
        <ul className="flex flex-col gap-1.5">
          {rows.map(({ key, text, lead, Icon }) => {
            const { lead: headline, rest } = lead ? splitLead(text) : { lead: "", rest: text };
            return (
              <li
                key={key}
                data-kind={key === "warning" ? "warning" : undefined}
                className="grid grid-cols-[14px_minmax(0,1fr)] items-start gap-2 text-form-label leading-normal text-muted-foreground"
              >
                {Icon ? (
                  <Icon
                    aria-hidden="true"
                    className={cn(
                      "mt-0.5 size-3.25",
                      key === "warning" ? "text-warning" : "text-subtle"
                    )}
                  />
                ) : (
                  <StateGlyph
                    className="mt-0.5"
                    size="sm"
                    state={working ? "running" : "stopped"}
                  />
                )}
                <span className="min-w-0 break-words">
                  {headline ? <b className="font-medium text-fg">{headline}</b> : null}
                  {rest}
                </span>
              </li>
            );
          })}
        </ul>
      ) : null}
    </SessionInspectorSection>
  );
}
