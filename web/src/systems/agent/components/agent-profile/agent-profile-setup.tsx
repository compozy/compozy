import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
/** How the agent is set up: one quiet list, every row one click from the thing it describes. */
import {
  Brain,
  ChevronRight,
  Clock,
  Lock,
  ShieldCheck,
  Sparkles,
  Wrench,
  type LucideIcon,
} from "@compozy/ui/icons";

import type { ReactNode } from "react";

import { HelpTip, Panel, Section, cn } from "@compozy/ui";

import {
  HOME_RUN_ROW_CLASS,
  HOME_RUN_SUBTITLE_CLASS,
  HOME_RUN_TITLE_CLASS,
} from "@/systems/dashboard/components/home-zone-shape";

import type { UseAgentRuntimeEditorResult } from "../../hooks/use-agent-runtime-editor";
import { AgentSetupModelRow } from "./agent-profile-model-row";
import { AgentSetupReserveModels } from "./agent-profile-reserve-models";

export function SetupRow({
  icon: Icon,
  title,
  summary,
  onOpen,
  locked,
  testId,
  help,
}: {
  icon: LucideIcon;
  title: string;
  summary: string;
  onOpen: () => void;
  locked: boolean;
  testId?: string;
  /** What the title means. It sits beside the row button, never inside it. */
  help?: { label: string; text: string };
}) {
  const Trail = locked ? Lock : ChevronRight;
  const row = (
    <button
      className={cn(
        HOME_RUN_ROW_CLASS,
        "w-full text-start transition-colors duration-base hover:bg-surface-2 focus-visible:shadow-focus-inset focus-visible:outline-none"
      )}
      data-testid={testId}
      onClick={onOpen}
      type="button"
    >
      <span className={cn("min-w-0", help && "pe-7")}>
        <span className={HOME_RUN_TITLE_CLASS}>
          <Icon aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
          <span className="truncate">{title}</span>
        </span>
        <span className={HOME_RUN_SUBTITLE_CLASS}>
          <span className="wrap-anywhere ps-6">{summary}</span>
        </span>
      </span>
      <Trail aria-hidden="true" className="size-3.5 text-faint" />
    </button>
  );
  if (!help) return row;
  return (
    <div className="relative">
      {row}
      <HelpTip className="absolute end-10 top-3.5 my-0" label={help.label}>
        {help.text}
      </HelpTip>
    </div>
  );
}

export interface AgentSetupSummaries {
  behavior: string;
  checkIns: string;
  memory: string;
  tools: string;
  permissions: string;
}

export function AgentProfileSetup({
  alwaysOn,
  owner,
  readOnly,
  summaries,
  model,
  addPlace,
  onOpenBehavior,
  onOpenCheckIns,
  onOpenMemory,
  onOpenTools,
  onOpenPermissions,
}: {
  alwaysOn: boolean;
  owner?: string;
  readOnly: boolean;
  summaries: AgentSetupSummaries;
  model: UseAgentRuntimeEditorResult;
  addPlace?: ReactNode;
  onOpenBehavior: () => void;
  onOpenCheckIns: () => void;
  onOpenMemory: () => void;
  onOpenTools: () => void;
  onOpenPermissions: () => void;
}) {
  const locale = useLocale();

  return (
    <Section
      label={m.agent_setup({}, { locale })}
      right={
        readOnly && owner ? (
          <span className="text-eyebrow text-muted-foreground">
            {m.agent_from({}, { locale })}
            {owner}
          </span>
        ) : undefined
      }
    >
      <Panel bodyClassName="p-0" className="overflow-hidden">
        <div className="divide-y divide-line-soft">
          <SetupRow
            icon={Sparkles}
            locked={readOnly}
            onOpen={onOpenBehavior}
            summary={summaries.behavior}
            testId="agent-setup-behavior"
            title={m.agent_instructions({}, { locale })}
          />
          <AgentSetupModelRow model={model} readOnly={readOnly} />
          <AgentSetupReserveModels
            fromExtension={readOnly && owner !== undefined}
            model={model}
            readOnly={readOnly}
          />
          {alwaysOn ? (
            <SetupRow
              help={{
                label: m.agent_about_heartbeat({}, { locale }),
                text: m.agent_heartbeat_meaning({}, { locale }),
              }}
              icon={Clock}
              locked={readOnly}
              onOpen={onOpenCheckIns}
              summary={summaries.checkIns}
              testId="agent-setup-check-ins"
              title={m.agent_heartbeat({}, { locale })}
            />
          ) : null}
          {alwaysOn ? (
            <SetupRow
              icon={Brain}
              locked={false}
              onOpen={onOpenMemory}
              summary={summaries.memory}
              testId="agent-setup-memory"
              title={m.agent_memory({}, { locale })}
            />
          ) : null}
          <SetupRow
            icon={Wrench}
            locked={readOnly}
            onOpen={onOpenTools}
            summary={summaries.tools}
            testId="agent-setup-tools"
            title={m.agent_tools({}, { locale })}
          />
          <SetupRow
            icon={ShieldCheck}
            locked={readOnly}
            onOpen={onOpenPermissions}
            summary={summaries.permissions}
            testId="agent-setup-permissions"
            title={m.agent_permissions({}, { locale })}
          />
          {addPlace}
        </div>
      </Panel>
    </Section>
  );
}
