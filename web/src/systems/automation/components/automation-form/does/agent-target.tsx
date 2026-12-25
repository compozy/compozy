import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { useRef } from "react";

import { Button, Field, FieldDescription, FieldError, FieldLabel, Textarea } from "@compozy/ui";

import type { AutomationFormModel } from "../../../hooks/use-automation-form";
import { detailChipsFor } from "../../../lib/automation-form-events";
import type { AutomationStart } from "../../../lib/automation-sentence";
import { AgentCommandSelect, type AgentPayload } from "@/systems/agent";

interface AgentTargetProps {
  agent: string;
  agentLocked: boolean;
  agents: AgentPayload[];
  agentsError?: string | null;
  agentsLoading?: boolean;
  form: AutomationFormModel;
  prompt: string;
  start: AutomationStart;
}

/** Ask an agent: the agent and the message. Event and link messages can insert event details. */
export function AgentTarget({
  agent,
  agentLocked,
  agents,
  agentsError = null,
  agentsLoading = false,
  form,
  prompt,
  start,
}: AgentTargetProps) {
  const locale = useLocale();

  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const chips = start === "schedule" ? [] : detailChipsFor(form.eventDef, locale);

  const insert = (value: string) => {
    const textarea = textareaRef.current;
    const from = textarea?.selectionStart ?? prompt.length;
    const to = textarea?.selectionEnd ?? prompt.length;
    form.onPromptChange(`${prompt.slice(0, from)}${value}${prompt.slice(to)}`);
    const caret = from + value.length;
    // Restore the caret after React commits the controlled value.
    requestAnimationFrame(() => {
      textarea?.focus();
      textarea?.setSelectionRange(caret, caret);
    });
  };

  return (
    <div className="flex flex-col gap-4">
      <Field data-invalid={form.agentMissing || undefined}>
        <FieldLabel htmlFor="automation-agent">{m.automation_agent({}, { locale })}</FieldLabel>
        <AgentCommandSelect
          agents={agents}
          disabled={agentLocked}
          error={agentsError}
          fieldLabel={m.automation_agent({}, { locale })}
          loading={agentsLoading}
          onChange={next => form.onAgentChange(next ?? "")}
          triggerId="automation-agent"
          triggerTestId="automation-agent-input"
          value={agent || null}
        />
        {form.agentMissing ? (
          <FieldError>
            {m.automation_choose_which_agent_should_get_the_message({}, { locale })}
          </FieldError>
        ) : null}
      </Field>
      <Field>
        <FieldLabel htmlFor="automation-prompt">{m.automation_message({}, { locale })}</FieldLabel>
        <Textarea
          className="min-h-24"
          data-testid="automation-prompt-input"
          id="automation-prompt"
          onChange={event => form.onPromptChange(event.target.value)}
          ref={textareaRef}
          value={prompt}
        />
        {start === "schedule" ? (
          <FieldDescription>{m.automation_sent_as_written({}, { locale })}</FieldDescription>
        ) : (
          <div className="flex flex-col gap-1.5">
            <FieldDescription>
              {m.automation_add_details_from_the_event({}, { locale })}
            </FieldDescription>
            <div
              aria-label={m.automation_event_details({}, { locale })}
              className="flex flex-wrap gap-1.5"
              role="group"
            >
              {chips.map(chip => (
                <Button
                  aria-label={m.automation_insert_label({ label: chip.label }, { locale })}
                  className="bg-info-tint font-mono"
                  key={chip.value}
                  onClick={() => insert(chip.value)}
                  size="xs"
                  type="button"
                  variant="ghost"
                >
                  {chip.label}
                </Button>
              ))}
            </div>
          </div>
        )}
      </Field>
    </div>
  );
}
