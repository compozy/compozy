import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";
import { Check, type LucideIcon, MessageSquare, Pencil, X } from "@compozy/ui/icons";

import { Field, FieldLabel, RadioCard, Textarea } from "@compozy/ui";

import {
  LOOP_REQUEST_DECISION_LABEL,
  type LoopRequestDecision,
} from "../../../lib/loop-request-vocabulary";

export interface LoopRequestDecisionBarProps {
  decisions: readonly LoopRequestDecision[];
  selected: LoopRequestDecision | null;
  disabled?: boolean;
  note: string;
  onNoteChange: (note: string) => void;
  onSelect: (decision: LoopRequestDecision) => void;
}

const DECISION_ICON: Record<LoopRequestDecision, LucideIcon> = {
  approve: Check,
  edit: Pencil,
  reject: X,
  respond: MessageSquare,
};

export function LoopRequestDecisionBar({
  decisions,
  selected,
  disabled,
  note,
  onNoteChange,
  onSelect,
}: LoopRequestDecisionBarProps) {
  const locale = useLocale();

  const noteId = useId();
  if (decisions.length === 0) return null;
  return (
    <div className="flex flex-col gap-3">
      <div
        aria-label={m.loops_decision({}, { locale })}
        className="flex flex-col gap-1.5"
        role="radiogroup"
      >
        {decisions.map(decision => {
          const isSelected = selected === decision;
          return (
            <RadioCard
              data-testid={`loop-request-decision-${decision}`}
              disabled={disabled}
              icon={DECISION_ICON[decision]}
              key={decision}
              onSelect={() => onSelect(decision)}
              selected={isSelected}
              title={LOOP_REQUEST_DECISION_LABEL(locale)[decision]}
            />
          );
        })}
      </div>
      {selected ? (
        <Field>
          <FieldLabel htmlFor={noteId}>
            {m.loops_note({}, { locale })}{" "}
            <span className="text-muted-foreground">{m.loops_optional({}, { locale })}</span>
          </FieldLabel>
          <Textarea
            data-testid="loop-request-note"
            disabled={disabled}
            id={noteId}
            onChange={event => onNoteChange(event.target.value)}
            rows={2}
            value={note}
          />
        </Field>
      ) : null}
    </div>
  );
}
