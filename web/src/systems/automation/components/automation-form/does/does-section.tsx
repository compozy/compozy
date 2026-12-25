import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Bot, Radar, Repeat2 } from "@compozy/ui/icons";

import type { AutomationFormModel } from "../../../hooks/use-automation-form";
import type { AutomationFormDraft } from "../../../lib/automation-form-draft";
import type { AutomationFormDoes } from "../../../lib/automation-sentence";
import {
  AutomationChoiceCards,
  AutomationLockLine,
  type AutomationChoice,
} from "../automation-choice-cards";
import { AutomationFormSection } from "../automation-form-section";
import { AgentTarget } from "./agent-target";
import { AlwaysOnTarget } from "./always-on-target";
import type { AgentPayload } from "@/systems/agent";
import { LoopTargetFields } from "@/systems/loops";

const fromLoopPageForLocale = (locale = getLocale()) =>
  m.automation_chosen_from_the_loop_page({}, { locale });

const doesChoicesForLocale = (
  locale = getLocale()
): readonly AutomationChoice<AutomationFormDoes>[] => [
  {
    value: "agent",
    icon: Bot,
    title: m.automation_ask_an_agent_2({}, { locale }),
    description: m.automation_send_a_message_to_an_agent_in_a({}, { locale }),
  },
  {
    value: "always-on",
    icon: Radar,
    title: m.automation_tell_an_always_on_agent_2({}, { locale }),
    description: m.automation_runs_a_read_only_check_on_the_always({}, { locale }),
  },
  {
    value: "loop",
    icon: Repeat2,
    title: m.automation_start_a_loop({}, { locale }),
    description: m.automation_run_one_of_your_loops_with_set_inputs({}, { locale }),
  },
];

/** What the fixed target is, with a lock: `summarizer 🔒`. */
function fixedTargetName(draft: AutomationFormDraft, does: AutomationFormDoes): string | null {
  if (does === "agent" || does === "always-on") return draft.agent_name.trim() || null;
  if (does === "loop") return draft.loop_target?.loop_name.trim() || null;
  return null;
}

interface DoesSectionProps {
  agents: AgentPayload[];
  agentsError?: string | null;
  agentsLoading?: boolean;
  draft: AutomationFormDraft;
  form: AutomationFormModel;
  lockedLoop?: string;
  mode: "create" | "edit";
  number: number;
}

/** Does: ask an agent, tell an always-on agent, or start a Loop. */
export function DoesSection({
  agents,
  agentsError,
  agentsLoading,
  draft,
  form,
  lockedLoop,
  mode,
  number,
}: DoesSectionProps) {
  const locale = useLocale();

  const seededFromLoop = mode === "create" && lockedLoop !== undefined;
  const targetLocked = mode === "edit" || seededFromLoop;
  const choices = doesChoicesForLocale(locale).map(choice => {
    if (targetLocked) {
      if (choice.value !== form.does) {
        return {
          ...choice,
          lockedReason: seededFromLoop
            ? fromLoopPageForLocale(locale)
            : m.automation_locked({}, { locale }),
        };
      }
      const name = fixedTargetName(draft, choice.value);
      return name
        ? { ...choice, description: <AutomationLockLine>{name}</AutomationLockLine> }
        : choice;
    }
    return choice;
  });

  return (
    <AutomationFormSection
      data-testid="automation-form-does"
      description={
        mode === "edit"
          ? m.automation_the_agent_and_the_kind_of_target_stay({}, { locale })
          : seededFromLoop
            ? `${fromLoopPageForLocale(locale)}.`
            : m.automation_what_should_happen({}, { locale })
      }
      number={number}
      title={m.automation_does({}, { locale })}
    >
      <AutomationChoiceCards
        choices={choices}
        label={m.automation_what_it_does({}, { locale })}
        onChange={form.onDoes}
        testIdPrefix="automation-does"
        value={form.does}
      />
      <div
        className="rounded-lg bg-sunken p-3.5"
        data-testid={`automation-does-inset-${form.does}`}
      >
        {form.does === "agent" ? (
          <AgentTarget
            agent={draft.agent_name}
            agentLocked={mode === "edit"}
            agents={agents}
            agentsError={agentsError}
            agentsLoading={agentsLoading}
            form={form}
            prompt={draft.prompt ?? ""}
            start={draft.start}
          />
        ) : null}
        {form.does === "always-on" ? (
          <AlwaysOnTarget
            agent={draft.agent_name}
            draft={draft}
            form={form}
            locked={mode === "edit"}
            prompt={draft.prompt ?? ""}
            workspaceId={form.effectiveScope === "workspace" ? (draft.workspace_id ?? "") : ""}
          />
        ) : null}
        {form.does === "loop" ? (
          <LoopTargetFields
            catalog={form.loopCatalog}
            identityDisabled={targetLocked}
            mode={mode}
            onChange={form.onLoopTargetChange}
            showMapping={draft.start !== "schedule"}
            value={form.loopTarget}
            workspaceId={form.loopWorkspaceId}
          />
        ) : null}
      </div>
    </AutomationFormSection>
  );
}
