/** The operator says how the case ended. A statement is a new fact: it can be withdrawn, not edited. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ChevronDown } from "@compozy/ui/icons";
import { useId, useState } from "react";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Popover,
  PopoverContent,
  Textarea,
  toast,
} from "@compozy/ui";

import { plural } from "../case-tracking-shared/format";
import { caseStateLabel } from "../case-tracking-shared/labels";
import { CaseStateMark } from "../case-tracking-shared/marks";
import {
  canStateNoAction,
  liveSessions,
  operatorResult,
  type StatementKind,
} from "../case-tracking-shared/statement";
import { useStatementFocus } from "./use-statement-focus";
import type { CaseViewModel } from "./use-case-view";

const ACTION: Record<StatementKind, typeof m.cases_mark_resolved> = {
  resolved: m.cases_mark_resolved,
  no_action: m.cases_mark_no_action,
};

function Confirmation({
  model,
  kind,
  onClose,
}: {
  model: CaseViewModel;
  kind: StatementKind;
  onClose: () => void;
}) {
  const locale = useLocale();
  const noteId = useId();
  const [note, setNote] = useState("");
  const live = liveSessions(model.data);
  const confirm = () => {
    if (!model.stateResult({ kind, note: note.trim() || undefined })) return;
    onClose();
    toast.message(m.cases_result_saved({ result: caseStateLabel(kind, locale) }, { locale }), {
      action: { label: m.cases_undo({}, { locale }), onClick: model.withdrawResult },
    });
  };
  return (
    <form
      className="flex flex-col gap-3 p-1"
      onSubmit={event => {
        event.preventDefault();
        confirm();
      }}
    >
      <h2 className="m-0 flex items-center gap-1.5 text-small-body font-medium text-fg-strong">
        <CaseStateMark state={kind} />
        {caseStateLabel(kind, locale)}
      </h2>
      {live > 0 ? (
        <p className="m-0 text-small-body text-fg-2">
          {plural(live, m.cases_result_live_one, m.cases_result_live_other, locale)}
        </p>
      ) : null}
      <div className="flex flex-col gap-1.5">
        <label className="text-xs text-muted-foreground" htmlFor={noteId}>
          {m.cases_result_note({}, { locale })}
        </label>
        <Textarea
          className="min-h-16"
          id={noteId}
          onChange={event => setNote(event.target.value)}
          value={note}
        />
      </div>
      {model.saveFailed ? (
        <p className="m-0 text-small-body text-destructive" role="alert">
          {m.cases_result_failed({}, { locale })}
        </p>
      ) : null}
      <div className="flex flex-wrap justify-end gap-2">
        <Button onClick={onClose} size="sm" type="button" variant="quiet">
          {m.cases_cancel({}, { locale })}
        </Button>
        <Button size="sm" type="submit">
          {ACTION[kind]({}, { locale })}
        </Button>
      </div>
    </form>
  );
}

export function StateResult({ model }: { model: CaseViewModel }) {
  const locale = useLocale();
  const { data, confirming: kind, confirm: setKind } = model;
  const stated = operatorResult(data) !== null;
  const button = useStatementFocus(stated);
  // Without access to the origin there is no control, not a disabled one (US-023.EC-5).
  if (!data.origin.accessible) return null;
  if (stated) {
    return (
      <Button
        onClick={() => {
          model.withdrawResult();
          toast.message(m.cases_event_withdrawn({}, { locale }));
        }}
        ref={button}
        size="sm"
        type="button"
        variant="secondary"
      >
        {m.cases_withdraw_result({}, { locale })}
      </Button>
    );
  }
  const kinds: StatementKind[] = canStateNoAction(data) ? ["resolved", "no_action"] : ["resolved"];
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={<Button ref={button} size="sm" type="button" variant="secondary" />}
        >
          {m.cases_state_result({}, { locale })}
          <ChevronDown aria-hidden="true" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-auto min-w-48">
          {kinds.map(item => (
            <DropdownMenuItem key={item} onClick={() => setKind(item)}>
              <CaseStateMark state={item} />
              {caseStateLabel(item, locale)}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      <Popover onOpenChange={open => (open ? null : setKind(null))} open={kind !== null}>
        <PopoverContent
          align="start"
          anchor={button}
          aria-label={m.cases_state_result({}, { locale })}
          className="w-80 max-w-[calc(100vw-1rem)]"
          finalFocus={button}
        >
          {kind ? <Confirmation kind={kind} model={model} onClose={() => setKind(null)} /> : null}
        </PopoverContent>
      </Popover>
    </>
  );
}
