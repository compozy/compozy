/** The sections of the panel, in the order that the state needs. */
import { CompanionBudgetSection } from "@/systems/session/components/always-on/companion/always-on-companion-budget";
import { CompanionNeedsYouSection } from "@/systems/session/components/always-on/companion/always-on-companion-needs-you";
import {
  CompanionMemoryToolsSection,
  CompanionSchedulesSection,
} from "@/systems/session/components/always-on/companion/always-on-companion-sections";
import {
  extractCompanionBudget,
  type CompanionProposalItem,
} from "@/systems/session/components/always-on/companion/always-on-companion-types";

import { ChecksSection } from "./checks";
import { Pace, StatusNote, WaitingSection } from "./companion-blocks";
import { dayOf, isAway, jobsOf, type MoveNotice, type PanelMode } from "./companion-data";
import { GOAL_NEEDS } from "./goal-needs";
import type { DraftLocale } from "./locale";
import { TeamSection } from "./team";
import { TodaySection } from "./today";
import { type assistantInstance, NOW } from "./world";

type Instance = ReturnType<typeof assistantInstance>;

const quiet = () => undefined;
const HANDLERS = { onPick: quiet, onSnooze: quiet, onUnsnooze: quiet, onDismiss: quiet };
const MCP_SERVERS = [
  { name: "Gmail", canWrite: true },
  { name: "Calendar", canWrite: true },
  { name: "Sentry", canWrite: false },
];

export function CompanionBody({
  mode,
  move,
  locale,
  instance,
  proposals,
  onAdd,
}: {
  mode: PanelMode;
  move?: MoveNotice;
  locale: DraftLocale;
  instance: Instance;
  proposals: CompanionProposalItem[];
  onAdd: () => void;
}) {
  const away = isAway(mode);
  const limited = mode === "daily-limit";
  return (
    <>
      <StatusNote mode={mode} move={move} />
      {mode === "team" || limited ? <TeamSection stopped={limited} /> : null}
      {away ? null : <NeedsBlock mode={mode} proposals={proposals} />}
      {mode === "team-approval" ? <TeamSection /> : null}
      <TodaySection
        day={dayOf(mode, locale)}
        incomplete={mode === "incomplete"}
        notices={mode === "limit-notices" ? 6 : 4}
      />
      {away ? null : <WaitingSection mode={mode} onAdd={onAdd} />}
      <ChecksSection empty={mode === "empty"} incomplete={mode === "incomplete"} />
      {away ? null : (
        <CompanionSchedulesSection
          canOpenSettings
          instance={instance}
          jobs={jobsOf(locale, mode === "empty")}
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
          mcpServers={MCP_SERVERS}
          memoryNotesCount={18}
          memoryRulesCount={5}
        />
      </section>
    </>
  );
}

function NeedsBlock({ mode, proposals }: { mode: PanelMode; proposals: CompanionProposalItem[] }) {
  return (
    <div id="needs">
      <CompanionNeedsYouSection
        handlers={HANDLERS}
        needs={mode === "team-approval" ? GOAL_NEEDS : undefined}
        now={NOW}
        proposals={proposals}
        readOnly={false}
        skillReviews={[]}
        unsatisfiedReads={[]}
      />
      {mode === "pace" ? <Pace /> : null}
    </div>
  );
}
