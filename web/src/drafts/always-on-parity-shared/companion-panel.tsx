/** The Assistant's companion panel: the shipped header and sections around the new blocks. */
import { Archive, Plus, TriangleAlert } from "@compozy/ui/icons";
import { useEffect, useRef, useState } from "react";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Eyebrow,
  Skeleton,
  Spinner,
} from "@compozy/ui";
import { useLocale } from "@compozy/i18n/react";

import { makeDetailJob } from "@/systems/automation/mocks/detail-fixtures";
import { CompanionBudgetSection } from "@/systems/session/components/always-on/companion/always-on-companion-budget";
import { CompanionPanelHeader } from "@/systems/session/components/always-on/companion/always-on-companion-header";
import { CompanionNeedsYouSection } from "@/systems/session/components/always-on/companion/always-on-companion-needs-you";
import {
  CompanionMemoryToolsSection,
  CompanionSchedulesSection,
} from "@/systems/session/components/always-on/companion/always-on-companion-sections";
import {
  companionStateBadge,
  extractCompanionBudget,
  type CompanionProposalItem,
} from "@/systems/session/components/always-on/companion/always-on-companion-types";

import { ChecksSection } from "./checks";
import { COMPANION_COPY } from "./companion-copy";
import { busyDay, DAY, incompleteDay, type DayCardData } from "./day";
import { useDraftCopy, type DraftLocale } from "./locale";
import { GOAL_NEEDS } from "./goal-ask";
import { TeamSection } from "./team";
import { TodaySection } from "./today";
import { WaitDialog } from "./wait-dialog";
import { WaitRow } from "./wait-row";
import { WAITS } from "./waits";
import { assistantInstance, NOW } from "./world";

export type PanelMode =
  | "today"
  | "answers"
  | "add"
  | "incomplete"
  | "limit-notices"
  | "pace"
  | "team"
  | "team-approval"
  | "daily-limit"
  | "moving"
  | "moved"
  | "empty"
  | "loading";

const quiet = () => undefined;
const HANDLERS = { onPick: quiet, onSnooze: quiet, onUnsnooze: quiet, onDismiss: quiet };

const PROPOSAL: Record<
  DraftLocale,
  Pick<CompanionProposalItem, "title" | "body" | "fact" | "source">
> = {
  en: {
    title: "Answer the two Northwind threads",
    body: "Write both answers as drafts. You send them.",
    fact: "Both threads wait since Friday, 1 January.",
    source: "Support inbox",
  },
  "pt-BR": {
    title: "Responder às duas conversas da Northwind",
    body: "Escrever as duas respostas como rascunho. Você envia.",
    fact: "As duas conversas esperam desde sexta-feira, 1 de janeiro.",
    source: "Caixa de suporte",
  },
};

const JOB_NAMES: Record<DraftLocale, readonly [string, string]> = {
  en: ["Morning brief", "Inbox and calendar"],
  "pt-BR": ["Resumo da manhã", "E-mail e agenda"],
};

function jobs(locale: DraftLocale, first: boolean) {
  const [brief, inbox] = JOB_NAMES[locale];
  const common = { target_kind: "agent_instance", timezone: "America/Sao_Paulo" } as const;
  return [
    makeDetailJob({
      ...common,
      id: "brief",
      name: brief,
      schedule: { mode: "cron", expr: "30 8 * * 1-5" },
      next_run: "2027-01-05T11:30:00Z",
      last_run: first ? undefined : { id: "run-brief", status: "completed" },
    }),
    makeDetailJob({
      ...common,
      id: "inbox",
      name: inbox,
      schedule: { mode: "every", interval: "30m" },
      next_run: "2027-01-04T19:00:00Z",
      last_run: first ? undefined : { id: "run-inbox", status: "completed" },
    }),
  ];
}

function dayOf(mode: PanelMode, locale: DraftLocale): DayCardData | undefined {
  if (mode === "empty") return undefined;
  if (mode === "incomplete") return incompleteDay(locale);
  if (mode === "limit-notices") return busyDay(locale);
  return DAY[locale];
}

/** Which block a state opens at, for the ones that sit below the first screen. */
const FOCUS: Partial<Record<PanelMode, string>> = {
  today: "today",
  "limit-notices": "today",
  answers: "waiting",
  incomplete: "checks",
  pace: "needs",
  team: "team",
  "team-approval": "needs",
};

function Pace() {
  const t = useDraftCopy(COMPANION_COPY);
  const [normal, setNormal] = useState(false);
  return (
    <div className="flex flex-col items-start gap-2 px-4 pb-4 text-small-body" role="status">
      {normal ? (
        <p className="text-muted-foreground">{t.normalAgain}</p>
      ) : (
        <>
          <p className="text-pretty text-muted-foreground">
            <span className="font-medium text-fg">{t.slowerKind}.</span> {t.slower}
          </p>
          <Button onClick={() => setNormal(true)} size="xs" type="button" variant="secondary">
            {t.normalPace}
          </Button>
        </>
      )}
    </div>
  );
}

/** Where a move of this agent stands, with the one thing that the person can do. */
export interface MoveNotice {
  title: string;
  body: string;
  action: string;
  onAction?: () => void;
  busy?: boolean;
  /** The agent is stopped and waits for the person. */
  attention?: boolean;
  /** The word in the panel header, when it is not "Moving" or "Moved". */
  badge?: string;
}

function StatusNote({ mode, move }: { mode: PanelMode; move?: MoveNotice }) {
  const t = useDraftCopy(COMPANION_COPY);
  if (mode === "daily-limit") {
    return (
      <section className="p-4">
        <Alert variant="warning">
          <TriangleAlert aria-hidden="true" className="size-4" />
          <AlertTitle>{t.limitTitle}</AlertTitle>
          <AlertDescription>{t.limitBody}</AlertDescription>
          <AlertActions>
            <Button size="xs" type="button" variant="secondary">
              {t.limitChange}
            </Button>
          </AlertActions>
        </Alert>
      </section>
    );
  }
  if (mode !== "moving" && mode !== "moved") return null;
  const moving = mode === "moving";
  const notice = move ?? {
    busy: moving,
    title: moving ? t.movingTitle : t.movedNote,
    body: moving ? t.movingBody : t.movedBody,
    action: moving ? t.preview : t.openThere,
  };
  return (
    <section className="p-4">
      <Alert role="status" variant={notice.attention ? "warning" : "neutral"}>
        {notice.busy ? (
          <Spinner className="size-4" />
        ) : notice.attention ? (
          <TriangleAlert aria-hidden="true" className="size-4" />
        ) : (
          <Archive aria-hidden="true" className="size-4" />
        )}
        <AlertTitle>{notice.title}</AlertTitle>
        <AlertDescription>{notice.body}</AlertDescription>
        <AlertActions>
          <Button onClick={notice.onAction} size="xs" type="button" variant="secondary">
            {notice.action}
          </Button>
        </AlertActions>
      </Alert>
    </section>
  );
}

function WaitingSection({ mode, onAdd }: { mode: PanelMode; onAdd: () => void }) {
  const t = useDraftCopy(COMPANION_COPY);
  const all = useDraftCopy(WAITS);
  const waits = mode === "empty" ? [] : mode === "answers" ? all : all.slice(0, 3);
  return (
    <section aria-label={t.waiting} className="flex flex-col gap-4 p-4" id="waiting">
      <div className="flex items-center justify-between gap-2">
        <Eyebrow className="text-fg">{t.waiting}</Eyebrow>
        <Button
          aria-label={t.waitingAdd}
          onClick={onAdd}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <Plus aria-hidden="true" className="size-3.5" />
        </Button>
      </div>
      {waits.length === 0 ? (
        <p className="text-small-body text-pretty text-muted-foreground">{t.waitingEmpty}</p>
      ) : (
        <div className="flex flex-col gap-5">
          {waits.map(wait => (
            <WaitRow key={wait.id} onChange={onAdd} wait={wait} />
          ))}
        </div>
      )}
    </section>
  );
}

function LoadingBody() {
  return (
    <div aria-busy="true" className="flex flex-col divide-y divide-line-soft">
      {[3, 4, 2].map((rows, block) => (
        <div className="flex flex-col gap-3 p-4" key={rows}>
          <Skeleton className="h-3 w-20" />
          {Array.from({ length: rows }, (_, row) => (
            <Skeleton
              className="h-4"
              key={row}
              style={{ width: `${92 - ((row * 17 + block * 9) % 40)}%` }}
            />
          ))}
        </div>
      ))}
    </div>
  );
}

export function CompanionPanel({
  mode,
  move,
  onClose,
}: {
  mode: PanelMode;
  move?: MoveNotice;
  onClose: () => void;
}) {
  const locale = useLocale();
  const t = useDraftCopy(COMPANION_COPY);
  const draftLocale: DraftLocale = locale === "pt-BR" ? "pt-BR" : "en";
  const [adding, setAdding] = useState(mode === "add");
  const scroller = useRef<HTMLDivElement>(null);
  const focus = FOCUS[mode];

  useEffect(() => {
    const box = scroller.current;
    const target = focus ? box?.querySelector<HTMLElement>(`#${focus}`) : null;
    if (!box || !target) return;
    const top = target.offsetTop - box.offsetTop;
    // The notices line closes the block, so this state opens at the end of it.
    const end = top + target.offsetHeight - box.clientHeight;
    box.scrollTop = mode === "limit-notices" ? Math.max(top, end) : top;
  }, [focus, mode]);

  const away = mode === "moving" || mode === "moved";
  const limited = mode === "daily-limit";
  const instance = assistantInstance({
    state: limited ? "paused" : "active",
    pause_reason: limited ? "daily_budget" : "",
    daily_budget_usage: {
      day: "2027-01-04",
      tokens: limited ? 1_184_000 : 412_000,
      known_usd: limited ? "6.00" : "2.35",
      has_unpriced_usage: false,
    },
  });
  const calm = mode === "empty" || mode === "loading" || away;
  const proposals: CompanionProposalItem[] = calm
    ? []
    : [
        {
          ...PROPOSAL[draftLocale],
          id: "report-threads:0",
          reportId: "report-threads",
          index: 0,
          createdAt: new Date(NOW.getTime() - 12 * 60_000).toISOString(),
          picksTracked: true,
          state: "pending",
        },
      ];
  const asks = mode === "team-approval";
  const team = mode === "team" || asks || limited;

  return (
    <aside aria-label="Assistant" className="flex h-full min-h-0 flex-col bg-canvas text-fg">
      <CompanionPanelHeader
        badge={
          away
            ? {
                label: move?.badge ?? (mode === "moving" ? t.moving : t.moved),
                tone: move?.attention ? "warning" : "neutral",
                avatarState: mode === "moving" ? "starting" : "paused",
              }
            : companionStateBadge(instance, proposals.length + Number(asks), false, locale)
        }
        canOpenSettings={!away}
        instance={instance}
        onCheckNow={quiet}
        onClose={onClose}
        onOpenSettings={quiet}
        onPreviewRead={quiet}
        onTogglePause={quiet}
        previewRunning={false}
        readOnly={away}
      />
      <div
        className="flex min-h-0 flex-1 flex-col divide-y divide-line-soft overflow-y-auto"
        ref={scroller}
      >
        {mode === "loading" ? (
          <LoadingBody />
        ) : (
          <>
            <StatusNote mode={mode} move={move} />
            {team && !asks ? <TeamSection stopped={limited} /> : null}
            {away ? null : (
              <div id="needs">
                <CompanionNeedsYouSection
                  handlers={HANDLERS}
                  needs={asks ? GOAL_NEEDS : undefined}
                  now={NOW}
                  proposals={proposals}
                  readOnly={false}
                  skillReviews={[]}
                  unsatisfiedReads={[]}
                />
                {mode === "pace" ? <Pace /> : null}
              </div>
            )}
            {asks ? <TeamSection /> : null}
            <TodaySection
              day={dayOf(mode, draftLocale)}
              incomplete={mode === "incomplete"}
              notices={mode === "limit-notices" ? 6 : 4}
            />
            {away ? null : <WaitingSection mode={mode} onAdd={() => setAdding(true)} />}
            <ChecksSection empty={mode === "empty"} incomplete={mode === "incomplete"} />
            {away ? null : (
              <CompanionSchedulesSection
                canOpenSettings
                instance={instance}
                jobs={jobs(draftLocale, mode === "empty")}
                now={NOW}
                onAddWatch={quiet}
                onPreviewJob={quiet}
                onToggleJob={quiet}
                readOnly={false}
                timeZone="America/Sao_Paulo"
              />
            )}
            <section className="flex flex-col gap-4 p-4">
              <CompanionBudgetSection
                budget={extractCompanionBudget(instance)}
                budgetAlertShownInHeader={limited}
                canOpenSettings={!away}
                onEditBudget={quiet}
              />
              <CompanionMemoryToolsSection
                mcpServers={[
                  { name: "Gmail", canWrite: true },
                  { name: "Calendar", canWrite: true },
                  { name: "Sentry", canWrite: false },
                ]}
                memoryNotesCount={18}
                memoryRulesCount={5}
              />
            </section>
          </>
        )}
      </div>
      {adding ? <WaitDialog onClose={() => setAdding(false)} /> : null}
    </aside>
  );
}
