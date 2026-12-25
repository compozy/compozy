import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { Button, Checkbox, Field, FieldLabel } from "@compozy/ui";

import {
  childSessionCountLabel,
  type SessionChildrenChoice,
  type SessionTreeAction,
} from "../lib/session-tree";

export interface SessionChildrenCheckboxProps {
  action: SessionTreeAction;
  choice: SessionChildrenChoice;
  disabled?: boolean;
  showCheckbox?: boolean;
}

/** The include-children answer shared by the archive and delete confirmations. */
export function SessionChildrenCheckbox({
  action,
  choice,
  disabled = false,
  showCheckbox = true,
}: SessionChildrenCheckboxProps) {
  const locale = useLocale();

  const id = `session-children-${action}`;
  const retry = choice.onRetryRead;
  return (
    <>
      {showCheckbox ? (
        <Field orientation="horizontal">
          <Checkbox
            id={id}
            checked={choice.included}
            disabled={disabled || choice.pending}
            data-testid="session-children-include"
            onCheckedChange={checked => choice.onIncludedChange(checked === true)}
          />
          <FieldLabel htmlFor={id}>
            {m.transcript_also({}, { locale })} {action}{" "}
            {choice.pending
              ? m.transcript_child_sessions({}, { locale })
              : childSessionCountLabel(choice.count, locale)}
          </FieldLabel>
        </Field>
      ) : null}
      {retry ? (
        <p role="alert" className="flex items-center gap-2 text-small-body text-destructive">
          {m.transcript_couldnt_read_child_sessions({}, { locale })}
          <Button type="button" variant="ghost" size="sm" onClick={retry}>
            {m.transcript_try_again({}, { locale })}
          </Button>
        </p>
      ) : null}
    </>
  );
}
