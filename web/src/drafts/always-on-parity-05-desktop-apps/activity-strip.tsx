/** Who uses an app now, with Stop. The desktop app keeps this strip above all windows. */
import { Square } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import type { DraftAgent } from "../always-on-agents-shared/fixtures";
import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { DESKTOP_APPS_COPY } from "./copy";

export function ActivityStrip({
  agent,
  app,
  waiting,
  onStop,
}: {
  agent: DraftAgent;
  app: string;
  /** The person uses the mouse or the keyboard, so the agent does nothing. */
  waiting: boolean;
  onStop: () => void;
}) {
  const t = useDraftCopy(DESKTOP_APPS_COPY);
  const [who, does, what] = waiting ? t.stripWaits(agent.label) : t.strip(agent.label, app);
  return (
    <div className="pointer-events-none fixed inset-x-0 top-1.5 z-50 flex justify-center px-3 max-md:top-15">
      <div
        aria-label={t.stripLabel}
        className="pointer-events-auto flex max-w-full items-center gap-2.5 rounded-full bg-popover py-1 ps-2 pe-1 text-small-body shadow-pop"
        role="group"
      >
        <AgentAvatar
          appearance={agent.appearance}
          className="shrink-0"
          label={agent.label}
          quietIdle
          size={22}
          still
        />
        <p className="min-w-0 text-pretty text-muted-foreground" role="status">
          <span className="font-medium text-fg">{who}</span>
          {does}
          {what ? <span className="font-medium text-fg">{what}</span> : null}
        </p>
        <Button className="shrink-0" onClick={onStop} size="sm" type="button" variant="secondary">
          <Square aria-hidden="true" className="size-3 fill-current" />
          {t.stop}
        </Button>
      </div>
    </div>
  );
}
