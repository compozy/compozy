import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { Button, Eyebrow } from "@compozy/ui";
import { ArrowUpRight } from "@compozy/ui/icons";

import { agentPauseCopy, type AgentInstancePayload } from "@/systems/agent/companion-view";

/** Why the team stands still, in two parts: the state, and what it means for the members. */
function teamReason(
  instance: AgentInstancePayload,
  locale: Locale
): { title: string; detail?: string } | null {
  const team = instance.team;
  if (team?.state === "disabled")
    return { title: m.session_background_team_disabled({}, { locale }) };
  if (team?.state !== "paused") return null;
  if (team.reason === "daily_budget")
    return {
      title: m.session_background_team_limit({}, { locale }),
      detail: m.session_background_team_limit_detail({}, { locale }),
    };
  return {
    title: m.session_background_team_paused({}, { locale }),
    detail: agentPauseCopy(instance, locale) || undefined,
  };
}

/** The Swarm that the agent leads. Without an open team there is no row. */
export function CompanionTeamSection({
  instance,
  onOpenTeam,
}: {
  instance: AgentInstancePayload;
  /** Absent where the panel has no session window beside it. */
  onOpenTeam?: () => void;
}) {
  const locale = useLocale();
  const team = instance.team;
  if (!team) return null;
  const title = m.session_background_team({}, { locale });
  const reason = teamReason(instance, locale);
  return (
    <section
      aria-label={title}
      className="flex flex-col gap-2 p-4"
      data-state={team.state}
      data-testid="companion-team"
    >
      <div className="flex items-center justify-between gap-2">
        <Eyebrow className="text-fg">{title}</Eyebrow>
        {onOpenTeam ? (
          <Button className="-me-1" onClick={onOpenTeam} size="xs" type="button" variant="quiet">
            {m.session_background_team_open({}, { locale })}
            <ArrowUpRight aria-hidden="true" className="size-3" />
          </Button>
        ) : null}
      </div>
      <div className="flex min-w-0 flex-col gap-0.5 text-small-body wrap-anywhere">
        <span className="font-medium text-fg tabular-nums">
          {m.session_background_team_working(
            { live: team.live.toLocaleString(locale), limit: team.limit.toLocaleString(locale) },
            { locale }
          )}
        </span>
        {reason ? <span className="text-fg">{reason.title}</span> : null}
        {reason?.detail ? (
          <span className="text-pretty text-muted-foreground">{reason.detail}</span>
        ) : null}
      </div>
    </section>
  );
}
