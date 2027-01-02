/** The plan of a move: what moves, what to connect again, what stays and what must finish first. */
import {
  ArrowUpRight,
  Brain,
  CalendarClock,
  Check,
  Coins,
  ClipboardList,
  Clock3,
  FileDiff,
  Hourglass,
  KeyRound,
  type LucideIcon,
  Inbox,
  MessageCircleQuestion,
  MessageSquare,
  MessagesSquare,
  Radar,
  Repeat,
  Send,
  ShieldQuestion,
  Sparkles,
  Target,
  TriangleAlert,
  UsersRound,
} from "@compozy/ui/icons";

import { Button, Skeleton } from "@compozy/ui";

import { SessionMoveSection } from "@/systems/session/components/session-move-dialog-parts";

import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { MOVE_COPY, type PlanItem } from "./copy";

const ICONS: Record<string, LucideIcon> = {
  memory: Brain,
  waits: Hourglass,
  schedules: CalendarClock,
  reports: ClipboardList,
  next: Clock3,
  used: Coins,
  gmail: Inbox,
  sentry: KeyRound,
  approval: ShieldQuestion,
  goal: Target,
  message: MessageSquare,
  files: FileDiff,
  question: MessageCircleQuestion,
  credential: KeyRound,
  "sent-action": Send,
  loop: Repeat,
  swarm: UsersRound,
  "child-session": MessagesSquare,
  monitor: Radar,
  "skill-review": Sparkles,
  uncommitted: FileDiff,
};

function PlanEntry({ item }: { item: PlanItem }) {
  const Icon = ICONS[item.id] ?? Check;
  return (
    <li className="flex min-w-0 gap-2.5 text-small-body">
      <Icon aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-subtle" />
      <span className="flex min-w-0 flex-col">
        <span className="font-medium wrap-anywhere text-fg">{item.title}</span>
        <span className="text-pretty text-muted-foreground">{item.line}</span>
      </span>
    </li>
  );
}

const GRID = "grid gap-x-6 gap-y-3 sm:grid-cols-2";

export function MovePlan({ blocked = false }: { blocked?: boolean }) {
  const t = useDraftCopy(MOVE_COPY);
  return (
    <div className="flex flex-col gap-4">
      {blocked ? (
        <Blockers />
      ) : (
        <p className="flex items-center gap-2 text-small-body">
          <Check aria-hidden="true" className="size-3.5 text-success" />
          <span className="text-muted-foreground">{t.finish}</span>
          <span className="font-medium text-fg">{t.nothing}</span>
        </p>
      )}
      <SessionMoveSection className="gap-3 border-t border-line-soft pt-4" label={t.moves}>
        <ul className={GRID}>
          {t.movesItems.map(item => (
            <PlanEntry item={item} key={item.id} />
          ))}
        </ul>
      </SessionMoveSection>
      <SessionMoveSection className="gap-3 border-t border-line-soft pt-4" label={t.connect}>
        <ul className={GRID}>
          {t.connectItems.map(item => (
            <PlanEntry item={item} key={item.id} />
          ))}
        </ul>
      </SessionMoveSection>
      <SessionMoveSection className="border-t border-line-soft pt-4" label={t.stays}>
        <ul className="flex flex-col gap-1.5 text-small-body text-pretty text-muted-foreground">
          {t.staysItems.map(line => (
            <li key={line}>{line}</li>
          ))}
        </ul>
      </SessionMoveSection>
    </div>
  );
}

/** Each blocker names the work and links to the place that ends it. */
function Blockers() {
  const t = useDraftCopy(MOVE_COPY);
  return (
    <section
      aria-label={t.finish}
      className="overflow-hidden rounded-lg bg-sunken"
      data-focus="blockers"
    >
      <h3 className="flex items-center gap-2 px-3.5 py-2.5 text-small-body font-medium text-fg">
        <TriangleAlert aria-hidden="true" className="size-3.5 text-warning" />
        {t.finish}
      </h3>
      <ul className="divide-y divide-line-soft border-t border-line-soft">
        {t.blockers.map(item => (
          <li
            className="flex flex-wrap items-center gap-x-4 gap-y-2 px-3.5 py-3 sm:flex-nowrap"
            key={item.id}
          >
            <span className="min-w-0 flex-1 max-sm:basis-full">
              <BlockerText item={item} />
            </span>
            <Button className="max-sm:ms-6" size="xs" type="button" variant="secondary">
              {item.link}
              <ArrowUpRight aria-hidden="true" />
            </Button>
          </li>
        ))}
      </ul>
    </section>
  );
}

function BlockerText({ item }: { item: PlanItem }) {
  const Icon = ICONS[item.id] ?? Check;
  return (
    <span className="flex min-w-0 gap-2.5 text-small-body">
      <Icon aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-subtle" />
      <span className="flex min-w-0 flex-col">
        <span className="font-medium text-fg">{item.title}</span>
        <span className="text-pretty text-muted-foreground">{item.line}</span>
      </span>
    </span>
  );
}

export function PlanLoading() {
  return (
    <div aria-busy="true" className="flex flex-col gap-5">
      {[6, 2].map(rows => (
        <div className="flex flex-col gap-3" key={rows}>
          <Skeleton className="h-3 w-24" />
          <div className={GRID}>
            {Array.from({ length: rows }, (_, row) => (
              <div className="flex flex-col gap-1.5" key={row}>
                <Skeleton className="h-3.5" style={{ width: `${34 + ((row * 13) % 24)}%` }} />
                <Skeleton className="h-3.5" style={{ width: `${62 + ((row * 17) % 30)}%` }} />
              </div>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}
