/** "State result" beside the result of a case, and "Withdraw result" while yours stands. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Popover,
  PopoverContent,
} from "@compozy/ui";
import { ChevronDown } from "@compozy/ui/icons";

import { useStateResultControl } from "../hooks/use-state-result-control";
import { STATEMENT_LABEL, statementKinds, workingSessions } from "../lib/statement";
import type { Case } from "../types";
import { StateResultForm } from "./state-result-form";

function StateResultControl({ data }: { data: Case }) {
  const locale = useLocale();
  const control = useStateResultControl(data);
  const { result, mine, kind, note, holderRef, chosenRef } = control;

  return (
    <span className="inline-flex" ref={holderRef}>
      {mine ? (
        <Button
          key="withdraw"
          onClick={() => control.withdraw(mine)}
          size="xs"
          type="button"
          variant="secondary"
        >
          {m.cases_withdraw_result({}, { locale })}
        </Button>
      ) : (
        <DropdownMenu key="state" onOpenChange={control.menuToggled}>
          <DropdownMenuTrigger render={<Button size="xs" type="button" variant="secondary" />}>
            {m.cases_state_result({}, { locale })}
            <ChevronDown aria-hidden="true" />
          </DropdownMenuTrigger>
          {/* A choice moves the focus into the confirmation, not back to the menu button. */}
          <DropdownMenuContent className="w-56" finalFocus={() => !chosenRef.current}>
            {statementKinds(data).map(value => (
              <DropdownMenuItem key={value} onClick={() => control.choose(value)}>
                {STATEMENT_LABEL[value]({}, { locale })}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
      <Popover
        onOpenChange={(open, details) => {
          // The menu gives up the focus as this opens, which must not close it.
          if (!open && !result.saving && details.reason !== "focus-out") control.close();
        }}
        open={kind !== null}
      >
        <PopoverContent
          align="start"
          anchor={holderRef}
          className="w-80 max-w-[calc(100vw-2rem)]"
          finalFocus={() => holderRef.current?.querySelector("button") ?? true}
        >
          {kind ? (
            <StateResultForm
              error={result.error}
              kind={kind}
              live={workingSessions(data)}
              note={note}
              onCancel={control.cancel}
              onConfirm={() => void control.confirm()}
              onNote={control.setNote}
              saving={result.saving}
            />
          ) : null}
        </PopoverContent>
      </Popover>
    </span>
  );
}

/** Only a reader of the origin can state a result, so anyone else gets no control. */
export function StateResult({ data }: { data: Case }) {
  if (!data.origin.accessible) return null;
  return <StateResultControl data={data} />;
}
