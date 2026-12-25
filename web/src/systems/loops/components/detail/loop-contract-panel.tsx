import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import {
  Bot,
  ChevronRight,
  ScrollText,
  Terminal,
  UserCheck,
  type LucideIcon,
} from "@compozy/ui/icons";

import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@compozy/ui";

import { loopOutcomeLabel } from "../../lib/loop-formatters";
import type { LoopContract, LoopContractVerification } from "../../types";
import { LoopSection } from "../loop-section";
import { ContractRow } from "./loop-contract-row";

const CRITERION_TYPE_ICONS = {
  "agent-judge": Bot,
  command: Terminal,
  human: UserCheck,
} as const satisfies Record<string, LucideIcon>;

/** Plain words for the criterion kind; the authored spelling stays in the definition. */
const criterionTypeLabelsForLocale = (locale = getLocale()): Record<string, string> => ({
  "agent-judge": m.loops_agent_review({}, { locale }),
  command: m.loops_command_2({}, { locale }),
  human: m.loops_you_approve({}, { locale }),
});

/** Plain words for the declared concurrency policy; unknown policies show as authored. */
const concurrencyLabelsForLocale = (locale = getLocale()): Record<string, string> => ({
  forbid: m.loops_one_run_at_a_time({}, { locale }),
  queue: m.loops_runs_wait_in_line({}, { locale }),
  allow: m.loops_runs_can_overlap({}, { locale }),
});

function criterionTypeLabel(type: string, locale = getLocale()): string {
  return Object.hasOwn(criterionTypeLabelsForLocale(locale), type)
    ? criterionTypeLabelsForLocale(locale)[type]
    : type;
}

function concurrencyLabel(concurrency: string, locale = getLocale()): string {
  return Object.hasOwn(concurrencyLabelsForLocale(locale), concurrency)
    ? concurrencyLabelsForLocale(locale)[concurrency]
    : concurrency;
}

function criterionTypeIcon(type: string): LucideIcon | undefined {
  if (Object.hasOwn(CRITERION_TYPE_ICONS, type)) {
    return CRITERION_TYPE_ICONS[type as keyof typeof CRITERION_TYPE_ICONS];
  }
  return undefined;
}

interface LoopContractPanelProps {
  contract: LoopContract;
  concurrency?: string;
}

/** Human-readable method line for one verification criterion. */
function verificationMethod(criterion: LoopContractVerification, locale = getLocale()): string {
  const parts: string[] = [];
  if (criterion.check) parts.push(criterion.check);
  if (criterion.expect)
    parts.push(m.loops_expects_expect({ expect: criterion.expect }, { locale }));
  if (criterion.agent) parts.push(m.loops_agent_agent_2({ agent: criterion.agent }, { locale }));
  if (criterion.tool) parts.push(m.loops_tool_tool_2({ tool: criterion.tool }, { locale }));
  if (criterion.rubric) parts.push(criterion.rubric);
  if (criterion.prompt) parts.push(criterion.prompt);
  return parts.join(" · ");
}

export function LoopContractPanel({ contract, concurrency }: LoopContractPanelProps) {
  const locale = useLocale();

  return (
    <LoopSection
      data-testid="loop-contract"
      icon={<ScrollText aria-hidden="true" />}
      title={m.loops_goal_and_finish_line({}, { locale })}
    >
      <div className="flex flex-col rounded-lg bg-card shadow-card">
        <LoopContractRows concurrency={concurrency} contract={contract} />
      </div>
    </LoopSection>
  );
}

/**
 * The contract rows without a shell, so a caller that already owns the card — the
 * run form's folded rail — composes them instead of nesting a second panel.
 */
function LoopContractRows({ contract, concurrency }: LoopContractPanelProps) {
  const locale = useLocale();

  const verification = contract.verification ?? [];
  const terminalStates = contract.terminal_states ?? [];
  return (
    <>
      <ContractRow label={m.loops_goal({}, { locale })}>
        <p className="text-small-body leading-relaxed text-fg">{contract.goal}</p>
      </ContractRow>
      <ContractRow label={m.loops_done_when({}, { locale })}>
        <p className="text-small-body leading-relaxed text-fg">{contract.definition_of_done}</p>
      </ContractRow>
      {verification.length > 0 ? (
        <ContractRow label={m.loops_how_it_checks_the_work({}, { locale })}>
          <div className="mt-2 flex flex-col gap-2">
            {verification.map(criterion => {
              const TypeIcon = criterionTypeIcon(criterion.type);
              return (
                <div key={criterion.id} className="flex items-start gap-2.5">
                  <span className="mt-0.5 inline-flex shrink-0 items-center gap-1.5 text-small-body text-muted-foreground">
                    {TypeIcon ? <TypeIcon aria-hidden="true" className="size-3.5" /> : null}
                    {criterionTypeLabel(criterion.type, locale)}
                  </span>
                  <div className="min-w-0">
                    <b className="text-small-body font-medium text-fg-strong">{criterion.id}</b>
                    <div className="mt-0.5 text-form-hint text-subtle">
                      {verificationMethod(criterion, locale) || "—"}
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        </ContractRow>
      ) : null}
      {terminalStates.length > 0 || concurrency ? (
        <Collapsible className="border-t border-line-soft">
          <CollapsibleTrigger className="group/details flex w-full items-center gap-1.5 px-4 py-3 text-left text-form-hint text-subtle hover:text-fg">
            <ChevronRight
              aria-hidden="true"
              className="size-3 shrink-0 app-motion-safe:transition-transform group-data-panel-open/details:rotate-90"
            />
            {m.loops_details({}, { locale })}
          </CollapsibleTrigger>
          <CollapsibleContent>
            {terminalStates.length > 0 ? (
              <ContractRow label={m.loops_how_a_run_can_end({}, { locale })}>
                {/* A constant enumeration, not live state: plain text, never status chips. */}
                <p className="text-small-body text-subtle" data-testid="loop-terminal-endings">
                  {terminalStates.map(state => loopOutcomeLabel(state, locale)).join(" · ")}
                </p>
              </ContractRow>
            ) : null}
            {concurrency ? (
              <ContractRow label={m.loops_overlapping_runs({}, { locale })}>
                <p className="text-small-body leading-relaxed text-fg" title={concurrency}>
                  {concurrencyLabel(concurrency, locale)}
                </p>
              </ContractRow>
            ) : null}
          </CollapsibleContent>
        </Collapsible>
      ) : null}
    </>
  );
}
