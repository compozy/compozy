/** Add or change a follow-up: the present dialog, with what closes it in place of the switch. */
import { CalendarClock } from "@compozy/ui/icons";
import { useId, useState } from "react";

import {
  DateTimePicker,
  Dialog,
  DialogContent,
  EntityDialogFooter,
  EntityDialogHeader,
  Field,
  FieldLabel,
  Input,
  PillGroup,
  dialogShellClass,
} from "@compozy/ui";

import { COMPANION_COPY } from "./companion-copy";
import { useDraftCopy } from "./hooks/use-draft-copy";
import type { Expects } from "./waits";
import { NOW } from "./world";

const DUE = new Date(NOW.getTime() + 140 * 60_000);

export function WaitDialog({ onClose }: { onClose: () => void }) {
  const t = useDraftCopy(COMPANION_COPY);
  const id = useId();
  const [closes, setCloses] = useState<Expects | "me">("approval");
  const [due, setDue] = useState<Date | null>(DUE);
  return (
    <Dialog onOpenChange={open => !open && onClose()} open>
      <DialogContent
        className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader icon={CalendarClock} onClose={onClose} title={t.addTitle} />
        <div className="flex flex-col gap-5 overflow-y-auto px-5 py-5">
          <Field>
            <FieldLabel htmlFor={`${id}-what`}>{t.addWhat}</FieldLabel>
            <Input defaultValue={t.addWhatValue} id={`${id}-what`} />
          </Field>
          <Field>
            <FieldLabel id={`${id}-closes`}>{t.closes}</FieldLabel>
            <PillGroup
              aria-labelledby={`${id}-closes`}
              className="flex-wrap"
              items={[
                { value: "approval", label: t.expects.approval },
                { value: "reply", label: t.expects.reply },
                { value: "file", label: t.expects.file },
                { value: "me", label: t.closesMe },
              ]}
              onChange={setCloses}
              value={closes}
            />
            <p className="text-small-body text-muted-foreground">{t.closesHint[closes]}</p>
          </Field>
          {closes === "me" ? null : (
            <div className="grid gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor={`${id}-person`}>{t.person}</FieldLabel>
                <Input defaultValue="Ana Ribeiro" id={`${id}-person`} />
              </Field>
              <Field>
                <FieldLabel htmlFor={`${id}-subject`}>{t.subject}</FieldLabel>
                <Input defaultValue="PO 1182" id={`${id}-subject`} />
              </Field>
            </div>
          )}
          <Field>
            <FieldLabel id={`${id}-date`}>{t.date}</FieldLabel>
            <DateTimePicker aria-labelledby={`${id}-date`} onValueChange={setDue} value={due} />
          </Field>
        </div>
        <EntityDialogFooter
          cancelLabel={t.cancel}
          onCancel={onClose}
          onPrimary={onClose}
          primaryLabel={t.add}
        />
      </DialogContent>
    </Dialog>
  );
}
