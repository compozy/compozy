import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { AlertTriangle, ChevronRight, Repeat2 } from "@compozy/ui/icons";

import {
  Button,
  cn,
  Empty,
  Eyebrow,
  Panel,
  Section,
  SkeletonRegion,
  StateGlyph,
  Surface,
} from "@compozy/ui";

import { useAgentIdentityView } from "@/systems/agent";
import { AgentIdentityMark } from "@/systems/agent/components/agent-identity-mark";
import { useSessionCreateActions } from "@/systems/session";
import { WorkspaceBadge } from "@/systems/workspace";

import { useElapsedNowSeconds } from "../hooks/use-elapsed-ticker";
import { formatHomeDurationSeconds } from "../lib/home-formatters";
import type { HomeRunCardModel, HomeWorkingNowStatus } from "../types";
import {
  HOME_RUN_ROW_CLASS,
  HOME_RUN_SUBTITLE_CLASS,
  HOME_RUN_TITLE_CLASS,
  HOME_ZONE_PAIR_CLASS,
} from "./home-zone-shape";
import { HomeWorkingNowSkeleton } from "./home-zone-skeletons";

export interface HomeWorkingNowProps {
  cards: HomeRunCardModel[];
  sessions?: HomeRunCardModel[];
  loops?: HomeRunCardModel[];
  sessionCount?: number;
  loopCount?: number;
  total: number;
  status: HomeWorkingNowStatus;
  errorMessage?: string | null;
  /** Reads the live work again; the error state offers it. */
  onRetry?: () => void;
  liveEnabled?: boolean;
}

function HomeSessionCard({ card, nowSeconds }: { card: HomeRunCardModel; nowSeconds: number }) {
  const locale = useLocale();

  // An unnamed session falls back to its agent, which reads by label, never by slug.
  const { label } = useAgentIdentityView(card.agentName, card.agentScope);
  const title = card.title === card.agentName ? label : card.title;
  const ticked =
    card.elapsedBaseSeconds + Math.max(0, nowSeconds - Math.floor(card.baseAtMs / 1000));

  const body = (
    <div
      className={`${HOME_RUN_ROW_CLASS} transition-colors duration-base hover:bg-surface-2`}
      data-slot="home-run-card"
    >
      <div className="min-w-0">
        <div className={HOME_RUN_TITLE_CLASS}>
          <StateGlyph state="running" />
          <AgentIdentityMark
            agentScope={card.agentScope}
            name={card.agentName}
            quietIdle
            size={20}
            state="working"
          />
          <span className="min-w-0 wrap-anywhere">{title}</span>
        </div>
        <p className={HOME_RUN_SUBTITLE_CLASS}>
          {card.project ? (
            <WorkspaceBadge
              className="max-w-40 shrink-[1000]"
              data-testid={`home-run-card-project-${card.key}`}
              identity={card.project.badge}
            />
          ) : null}
          <span className="min-w-0 line-clamp-2 wrap-anywhere">{card.subtitle}</span>
        </p>
      </div>
      <span className="text-meta tabular-nums text-muted-foreground">
        {formatHomeDurationSeconds(ticked, "clock", locale)}
      </span>
    </div>
  );

  if (card.sessionLink) {
    return (
      <Link
        className="block min-w-0 focus-visible:shadow-focus-inset focus-visible:outline-none"
        params={{ name: card.sessionLink.agentName, id: card.sessionLink.sessionId }}
        search={card.project ? { workspace: card.project.binding } : undefined}
        to="/agents/$name/sessions/$id"
      >
        {body}
      </Link>
    );
  }
  return body;
}

function HomeLoopCard({ card, nowSeconds }: { card: HomeRunCardModel; nowSeconds: number }) {
  const locale = useLocale();

  const ticked =
    card.elapsedBaseSeconds + Math.max(0, nowSeconds - Math.floor(card.baseAtMs / 1000));
  const stepsTotal = card.stepsTotal ?? 0;
  const stepsDone = card.stepsDone ?? 0;
  const share = stepsTotal > 0 ? Math.min(1, stepsDone / stepsTotal) : 0;

  const body = (
    <div
      className={`${HOME_RUN_ROW_CLASS} transition-colors duration-base hover:bg-surface-2`}
      data-slot="home-loop-card"
    >
      <div className="min-w-0">
        <div className={HOME_RUN_TITLE_CLASS}>
          <StateGlyph state={card.loopStatus === "waiting" ? "attention" : "running"} />
          <Repeat2 aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
          <span className="min-w-0 wrap-anywhere">{card.title}</span>
        </div>
        <p className={HOME_RUN_SUBTITLE_CLASS}>
          {card.project ? (
            <WorkspaceBadge
              className="max-w-40 shrink-[1000]"
              data-testid={`home-run-card-project-${card.key}`}
              identity={card.project.badge}
            />
          ) : null}
          <span className="min-w-0 line-clamp-2 wrap-anywhere">{card.subtitle}</span>
        </p>
      </div>
      <span className="flex items-center gap-3">
        {stepsTotal > 0 ? (
          <span
            aria-hidden="true"
            className="h-1 w-14 overflow-hidden rounded-pill bg-surface-2 @max-xl/home:hidden"
          >
            <span
              className="block h-full rounded-pill bg-viz-bar"
              style={{ width: `${Math.round(share * 100)}%` }}
            />
          </span>
        ) : null}
        <span className="text-meta tabular-nums text-muted-foreground">
          {formatHomeDurationSeconds(ticked, "clock", locale)}
        </span>
      </span>
    </div>
  );

  if (card.loopRunLink) {
    const workspace = card.project?.binding ?? card.loopRunLink.workspaceId;
    return (
      <Link
        className="block min-w-0 focus-visible:shadow-focus-inset focus-visible:outline-none"
        params={{ runId: card.loopRunLink.runId }}
        search={workspace ? { workspace } : undefined}
        to="/loop-runs/$runId"
      >
        {body}
      </Link>
    );
  }
  return body;
}

function HomeWorkingColumn({
  label,
  total,
  items,
  showHead,
  viewAllTo,
  nowSeconds,
}: {
  label: string;
  total: number;
  items: readonly HomeRunCardModel[];
  showHead: boolean;
  viewAllTo: "/sessions" | "/loop-runs";
  nowSeconds: number;
}) {
  const locale = useLocale();

  return (
    <div className="flex min-w-0 flex-col gap-2">
      {showHead ? (
        <Eyebrow className="flex items-center gap-1.5 px-1 text-subtle">
          {label} <span className="font-mono text-micro text-faint">{total}</span>
        </Eyebrow>
      ) : null}
      <Panel
        bodyClassName="p-0"
        className="overflow-hidden"
        foot={
          total > items.length ? (
            <Button nativeButton={false} render={<Link to={viewAllTo} />} size="sm" variant="link">
              {m.dashboard_view_all({}, { locale })}
              {total}
              <ChevronRight aria-hidden="true" />
            </Button>
          ) : undefined
        }
      >
        <div className="divide-y divide-line-soft">
          {items.map(card =>
            card.kind === "loop_run" ? (
              <HomeLoopCard card={card} key={card.key} nowSeconds={nowSeconds} />
            ) : (
              <HomeSessionCard card={card} key={card.key} nowSeconds={nowSeconds} />
            )
          )}
        </div>
      </Panel>
    </div>
  );
}

function HomeWorkingNowEmpty({ onStartSession }: { onStartSession: () => void }) {
  const locale = useLocale();

  return (
    <Surface
      className="flex flex-wrap items-center justify-between gap-3"
      data-slot="home-working-now-empty"
    >
      <p className="text-small-body text-subtle">
        {m.dashboard_no_agents_working_right_now({}, { locale })}
      </p>
      <Button onClick={onStartSession} size="sm" variant="neutral">
        {m.dashboard_start_a_session({}, { locale })}
      </Button>
    </Surface>
  );
}

// A source failed while another returned cards: the list is shown but flagged
// incomplete so a dropped session or Loop is never passed off as "all of it".
function HomeWorkingNowPartialNote() {
  const locale = useLocale();

  return (
    <div
      className="flex items-center gap-2 px-1 text-small-body text-warning"
      data-slot="home-working-now-partial"
    >
      <AlertTriangle aria-hidden="true" className="size-3.5 shrink-0" />
      <span>{m.dashboard_some_live_work_could_not_be_loaded_this({}, { locale })}</span>
    </div>
  );
}

function resolveWorkingNowGroups(
  props: HomeWorkingNowProps,
  locale: Locale = getLocale()
): {
  sessions: HomeRunCardModel[];
  loops: HomeRunCardModel[];
  sessionTotal: number;
  loopTotal: number;
  both: boolean;
  headerLinkTo: "/loop-runs" | "/sessions";
  headerLinkLabel: string;
} {
  const sessions = props.sessions ?? props.cards.filter(card => card.kind === "session");
  const loops = props.loops ?? props.cards.filter(card => card.kind === "loop_run");
  // A failed refresh keeps the last rows but has no count, so a head never counts less than its rows.
  const sessionTotal = Math.max(props.sessionCount ?? 0, sessions.length);
  const loopTotal = Math.max(props.loopCount ?? 0, loops.length);
  const both = sessions.length > 0 && loops.length > 0;
  const loopsOnly = sessions.length === 0 && loops.length > 0;
  return {
    sessions,
    loops,
    sessionTotal,
    loopTotal,
    both,
    headerLinkTo: loopsOnly ? "/loop-runs" : "/sessions",
    headerLinkLabel: loopsOnly
      ? m.dashboard_open_loop_runs({}, { locale })
      : m.dashboard_open_sessions({}, { locale }),
  };
}

function HomeWorkingNowBody({
  status,
  errorMessage,
  cardsLength,
  sessions,
  loops,
  sessionTotal,
  loopTotal,
  both,
  nowSeconds,
  onRetry,
  onStartSession,
}: {
  status: HomeWorkingNowStatus;
  errorMessage?: string | null;
  cardsLength: number;
  sessions: readonly HomeRunCardModel[];
  loops: readonly HomeRunCardModel[];
  sessionTotal: number;
  loopTotal: number;
  both: boolean;
  nowSeconds: number;
  onRetry?: () => void;
  onStartSession: () => void;
}) {
  const locale = useLocale();

  if (status === "error") {
    return (
      <Empty
        action={
          onRetry ? (
            <Button onClick={onRetry} size="sm" type="button" variant="neutral">
              {m.dashboard_retry({}, { locale })}
            </Button>
          ) : undefined
        }
        data-slot="home-working-now-error"
        description={errorMessage ?? m.dashboard_try_again_in_a_moment({}, { locale })}
        icon={AlertTriangle}
        title={m.dashboard_couldnt_load_live_work({}, { locale })}
      />
    );
  }
  if (cardsLength === 0) {
    return <HomeWorkingNowEmpty onStartSession={onStartSession} />;
  }
  return (
    <>
      {status === "partial" ? <HomeWorkingNowPartialNote /> : null}
      <div className={both ? cn(HOME_ZONE_PAIR_CLASS, "items-start") : undefined}>
        {sessions.length > 0 ? (
          <HomeWorkingColumn
            items={sessions}
            label={m.dashboard_sessions({}, { locale })}
            nowSeconds={nowSeconds}
            showHead={both}
            total={sessionTotal}
            viewAllTo="/sessions"
          />
        ) : null}
        {loops.length > 0 ? (
          <HomeWorkingColumn
            items={loops}
            label="Loops"
            nowSeconds={nowSeconds}
            showHead={both}
            total={loopTotal}
            viewAllTo="/loop-runs"
          />
        ) : null}
      </div>
    </>
  );
}

/**
 * Zone 3 — live work cards for active sessions and live Loop runs; a single
 * shared ticker keeps every elapsed timer in lockstep. Sessions and Loops sit
 * side by side when both are active, and take full width when only one runs.
 */
export function HomeWorkingNow(props: HomeWorkingNowProps) {
  const locale = useLocale();

  const { cards, total, status, errorMessage, onRetry, liveEnabled = true } = props;
  const nowSeconds = useElapsedNowSeconds(liveEnabled);
  const sessionCreate = useSessionCreateActions();
  const groups = resolveWorkingNowGroups(props, locale);

  // Its own read is still out: the zone in its loading shape, not a count of zero.
  if (status === "loading" && cards.length === 0) {
    return (
      <SkeletonRegion label={m.dashboard_loading_live_work({}, { locale })}>
        <HomeWorkingNowSkeleton />
      </SkeletonRegion>
    );
  }

  // A failed source leaves the total open: the error or the partial note states the gap instead.
  const complete = status !== "error" && status !== "partial";

  return (
    <Section
      bodyClassName="flex flex-1 flex-col gap-2.5"
      className="flex min-h-full flex-col"
      count={complete ? total : undefined}
      label={m.dashboard_working_now({}, { locale })}
      right={
        <Button
          nativeButton={false}
          render={<Link to={groups.headerLinkTo} />}
          size="sm"
          variant="link"
        >
          {groups.headerLinkLabel}
          <ChevronRight aria-hidden="true" />
        </Button>
      }
    >
      <HomeWorkingNowBody
        both={groups.both}
        cardsLength={cards.length}
        errorMessage={errorMessage}
        loopTotal={groups.loopTotal}
        loops={groups.loops}
        nowSeconds={nowSeconds}
        onRetry={onRetry}
        onStartSession={() => sessionCreate.openForAgent("")}
        sessionTotal={groups.sessionTotal}
        sessions={groups.sessions}
        status={status}
      />
    </Section>
  );
}
