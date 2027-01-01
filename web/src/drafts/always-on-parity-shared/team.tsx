/** The Swarm that this agent leads: how many members work, and the way to its panel. */
import { ArrowUpRight } from "@compozy/ui/icons";

import { Button, Eyebrow } from "@compozy/ui";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { COMPANION_COPY } from "./companion-copy";
import { useDraftCopy } from "./hooks/use-draft-copy";

const MEMBERS = [
  { id: "german", label: "German" },
  { id: "spanish", label: "Spanish" },
  { id: "portuguese", label: "Portuguese" },
  { id: "review", label: "Review" },
];

export function TeamSection({ stopped = false }: { stopped?: boolean }) {
  const t = useDraftCopy(COMPANION_COPY);
  const working = stopped ? 0 : 3;
  return (
    <section aria-label={t.team} className="flex flex-col gap-3 p-4" id="team">
      <div className="flex items-center justify-between gap-2">
        <Eyebrow className="text-fg">{t.team}</Eyebrow>
        <Button className="-me-1" size="xs" type="button" variant="quiet">
          {t.teamOpen}
          <ArrowUpRight aria-hidden="true" className="size-3" />
        </Button>
      </div>
      <div className="flex items-center gap-3">
        <span className="flex shrink-0 gap-1">
          {MEMBERS.map((member, index) => (
            <AgentAvatar
              appearance={{ avatar: "generated", seed: `parity-${member.id}` }}
              key={member.id}
              label={member.label}
              quietIdle
              size={24}
              state={index < working ? "working" : stopped ? "paused" : "idle"}
              surfaceClassName="ring-canvas"
            />
          ))}
        </span>
        <div className="flex min-w-0 flex-col text-small-body">
          <span className="font-medium text-fg">{t.teamWorking(working, MEMBERS.length)}</span>
          <span className="text-pretty text-muted-foreground">
            {stopped ? t.teamStopped : t.teamTask}
          </span>
        </div>
      </div>
    </section>
  );
}
