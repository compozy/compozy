import * as m from "@compozy/i18n/messages/settings_layout";
import { useLocale } from "@compozy/i18n/react";
import { OctagonX } from "@compozy/ui/icons";

import { Alert, AlertDescription, AlertTitle, Button } from "@compozy/ui";

export interface WindowManagerBindingConflictProps {
  /** What was refused, in the operator's words: a chord glyph or an alias. */
  claim: string;
  /** Registry title of the command that holds it today. */
  ownerTitle: string;
  /** What the transfer costs the current owner. */
  consequence: string;
  overwriteLabel: string;
  testId: string;
  onOverwrite: () => void;
  onCancel: () => void;
}

/**
 * A refused claim, named and reversible.
 *
 * The daemon decided this, so the culprit is named rather than described, and
 * the transfer is an explicit act — taking a binding away from another command
 * is destructive and wears that weight (US-022.AC-2, US-023.AC-2).
 */
export function WindowManagerBindingConflict({
  claim,
  ownerTitle,
  consequence,
  overwriteLabel,
  testId,
  onOverwrite,
  onCancel,
}: WindowManagerBindingConflictProps) {
  const locale = useLocale();

  return (
    <Alert data-testid={testId} variant="destructive">
      <OctagonX aria-hidden="true" />
      <AlertTitle>
        {claim}
        {m.settings_layout_is_already_used_by({}, { locale })}
        {ownerTitle}
      </AlertTitle>
      <AlertDescription>{consequence}</AlertDescription>
      <div className="col-start-2 flex items-center gap-2 pt-0.5">
        <Button size="sm" type="button" variant="destructive" onClick={onOverwrite}>
          {overwriteLabel}
        </Button>
        <Button size="sm" type="button" variant="ghost" onClick={onCancel}>
          {m.settings_layout_cancel({}, { locale })}
        </Button>
      </div>
    </Alert>
  );
}
