/** The plan of a move: what moves, what to connect again, what stays and what must end first. */
import * as m from "@compozy/i18n/messages/agent_moves";
import { useLocale } from "@compozy/i18n/react";
import {
  ArrowUpRight,
  Brain,
  CalendarClock,
  Check,
  ClipboardList,
  Clock3,
  Coins,
  FileDiff,
  FileText,
  Globe,
  Hourglass,
  KeyRound,
  Link2,
  type LucideIcon,
  MessageCircleQuestion,
  MessageSquare,
  MessagesSquare,
  Radar,
  Repeat,
  Send,
  ShieldCheck,
  ShieldQuestion,
  Sparkles,
  Target,
  TriangleAlert,
  UsersRound,
  Wrench,
} from "@compozy/ui/icons";

import { Alert, AlertActions, AlertDescription, AlertTitle, Button, Skeleton } from "@compozy/ui";

import type { AgentMove } from "@/systems/agent/companion-view";

import {
  agentMoveBlockers,
  type AgentMoveBlockerPlace,
  type AgentMoveBlockerView,
} from "../../lib/agent-move-blockers";
import {
  agentMoveConnectRows,
  agentMoveDefinitionFiles,
  agentMoveRows,
  agentMoveStaysLines,
  type AgentMovePlanKind,
  type AgentMovePlanRow,
} from "../../lib/agent-move-plan";
import { SessionMoveSection } from "../session-move-dialog-parts";

const ROW_ICONS: Record<AgentMovePlanKind, LucideIcon> = {
  definition: FileText,
  skills: Sparkles,
  memory: Brain,
  waits: Hourglass,
  schedules: CalendarClock,
  reports: ClipboardList,
  records: ShieldCheck,
  usage: Coins,
  secret: KeyRound,
  tool: Wrench,
  browser: Globe,
  webhook: Link2,
};

const BLOCKER_ICONS: Readonly<Record<string, LucideIcon>> = {
  approval: ShieldQuestion,
  question: MessageCircleQuestion,
  credential_request: KeyRound,
  action_in_flight: Send,
  goal: Target,
  loop: Repeat,
  swarm: UsersRound,
  child_session: MessagesSquare,
  queued_message: MessageSquare,
  terminal_monitor: Radar,
  browser_monitor: Radar,
  skill_review: Sparkles,
  uncommitted_work: FileDiff,
  unpushed_work: FileDiff,
  check_in_progress: Clock3,
  automation_conflict: CalendarClock,
};

const GRID = "grid gap-x-6 gap-y-3 sm:grid-cols-2";
const SECTION = "gap-3 border-t border-line-soft pt-4";

function PlanText({ icon: Icon, title, line }: { icon: LucideIcon; title: string; line?: string }) {
  return (
    <span className="flex min-w-0 gap-2.5 text-small-body">
      <Icon aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-subtle" />
      <span className="flex min-w-0 flex-col">
        <span className="wrap-anywhere text-fg">{title}</span>
        {line ? <span className="wrap-anywhere text-muted-foreground">{line}</span> : null}
      </span>
    </span>
  );
}

function PlanRows({ label, rows }: { label: string; rows: readonly AgentMovePlanRow[] }) {
  if (rows.length === 0) return null;
  return (
    <SessionMoveSection className={SECTION} label={label}>
      <ul className={GRID}>
        {rows.map(row => (
          <li className="min-w-0" key={row.id}>
            <PlanText icon={ROW_ICONS[row.kind]} line={row.line} title={row.title} />
          </li>
        ))}
      </ul>
    </SessionMoveSection>
  );
}

function Blockers({
  rows,
  onOpen,
}: {
  rows: readonly AgentMoveBlockerView[];
  onOpen: (place: AgentMoveBlockerPlace) => void;
}) {
  const locale = useLocale();
  const label = m.agent_moves_group_finish({}, { locale });
  return (
    <section
      aria-label={label}
      className="overflow-hidden rounded-lg bg-sunken"
      data-testid="agent-move-blockers"
    >
      <h3 className="flex items-center gap-2 px-3.5 py-2.5 text-small-body font-medium text-fg">
        <TriangleAlert aria-hidden="true" className="size-3.5 text-warning" />
        {label}
      </h3>
      <ul className="divide-y divide-line-soft border-t border-line-soft">
        {rows.map(row => (
          <li
            className="flex flex-wrap items-center gap-x-4 gap-y-2 px-3.5 py-3 sm:flex-nowrap"
            data-testid={`agent-move-blocker-${row.code}`}
            key={row.id}
          >
            <span className="min-w-0 flex-1 max-sm:basis-full">
              <PlanText
                icon={BLOCKER_ICONS[row.code] ?? TriangleAlert}
                line={row.line}
                title={row.title}
              />
            </span>
            <BlockerLink link={row.link} onOpen={onOpen} title={row.title} />
          </li>
        ))}
      </ul>
    </section>
  );
}

function BlockerLink({
  link,
  title,
  onOpen,
}: {
  link: AgentMoveBlockerView["link"];
  title: string;
  onOpen: (place: AgentMoveBlockerPlace) => void;
}) {
  if (!link) return null;
  return (
    <Button
      aria-description={title}
      className="max-sm:ms-6"
      onClick={() => onOpen(link.place)}
      size="xs"
      type="button"
      variant="secondary"
    >
      {link.label}
      <ArrowUpRight aria-hidden="true" />
    </Button>
  );
}

/** Two agents with the same name and different files: no move joins them. */
function DefinitionDiffers({
  move,
  agent,
  remote,
  onOpen,
}: {
  move: AgentMove;
  agent: string;
  remote: boolean;
  onOpen: (place: AgentMoveBlockerPlace) => void;
}) {
  const locale = useLocale();
  const files = agentMoveDefinitionFiles(move, locale);
  if (files.length === 0) return null;
  const target = move.target.computer_name;
  return (
    <Alert data-testid="agent-move-definition" variant="warning">
      <TriangleAlert aria-hidden="true" className="size-4" />
      <AlertTitle>{m.agent_moves_definition({ target, agent }, { locale })}</AlertTitle>
      <AlertDescription className="flex flex-col gap-2.5">
        <span>{m.agent_moves_definition_body({ target }, { locale })}</span>
        <ul className="flex flex-col gap-1">
          {files.map(file => (
            <li className="flex flex-wrap items-baseline gap-x-3" key={file.path}>
              <code className="wrap-anywhere font-mono text-mono-id text-fg">{file.path}</code>
              <span>{file.state}</span>
            </li>
          ))}
        </ul>
      </AlertDescription>
      {remote ? null : (
        <AlertActions>
          <Button
            onClick={() => onOpen({ kind: "instructions" })}
            size="xs"
            type="button"
            variant="secondary"
          >
            {m.agent_moves_open_instructions({}, { locale })}
          </Button>
        </AlertActions>
      )}
    </Alert>
  );
}

function NothingBlocks() {
  const locale = useLocale();
  return (
    <p className="flex items-center gap-2 text-small-body" data-testid="agent-move-clear">
      <Check aria-hidden="true" className="size-3.5 text-success" />
      <span className="text-muted-foreground">{m.agent_moves_group_finish({}, { locale })}</span>
      <span className="font-medium text-fg">{m.agent_moves_nothing({}, { locale })}</span>
    </p>
  );
}

function StaysSection({ move }: { move: AgentMove }) {
  const locale = useLocale();
  const lines = agentMoveStaysLines(move, locale);
  if (lines.length === 0) return null;
  return (
    <SessionMoveSection className={SECTION} label={m.agent_moves_group_stays({}, { locale })}>
      <ul className="flex flex-col gap-1.5 text-small-body text-pretty text-muted-foreground">
        {lines.map(line => (
          <li key={line.id}>{line.text}</li>
        ))}
      </ul>
    </SessionMoveSection>
  );
}

export interface AgentMovePlanViewProps {
  move: AgentMove;
  /** The agent as the person knows it. */
  agent: string;
  mainSessionId: string;
  /** The agent runs on another computer, so this client cannot open its instructions or schedules. */
  remote?: boolean;
  onOpenBlocker: (place: AgentMoveBlockerPlace) => void;
}

export function AgentMovePlanView({
  move,
  agent,
  mainSessionId,
  remote = false,
  onOpenBlocker,
}: AgentMovePlanViewProps) {
  const locale = useLocale();
  const blockers = agentMoveBlockers(move, { agent, mainSessionId, remote }, locale);
  return (
    <div className="flex flex-col gap-4" data-testid="agent-move-plan">
      <DefinitionDiffers agent={agent} move={move} onOpen={onOpenBlocker} remote={remote} />
      {blockers.length > 0 ? <Blockers onOpen={onOpenBlocker} rows={blockers} /> : null}
      {move.blockers.length === 0 ? <NothingBlocks /> : null}
      <PlanRows
        label={m.agent_moves_group_moves({}, { locale })}
        rows={agentMoveRows(move, locale)}
      />
      <PlanRows
        label={m.agent_moves_group_connect({}, { locale })}
        rows={agentMoveConnectRows(move, locale)}
      />
      <StaysSection move={move} />
    </div>
  );
}

const LOADING_SECTIONS = [
  { id: "moves", widths: ["w-2/5", "w-1/2", "w-3/5", "w-1/3", "w-2/3", "w-1/4"] },
  { id: "connect", widths: ["w-2/5", "w-1/2"] },
] as const;

export function AgentMovePlanLoading() {
  return (
    <div aria-busy="true" className="flex flex-col gap-5" data-testid="agent-move-plan-loading">
      {LOADING_SECTIONS.map(section => (
        <div className="flex flex-col gap-3" key={section.id}>
          <Skeleton className="h-3 w-24" />
          <div className={GRID}>
            {section.widths.map(width => (
              <Skeleton className={`h-3.5 ${width}`} key={width} />
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}
