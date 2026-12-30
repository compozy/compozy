import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import {
  Label,
  DateTimePicker,
  Dialog,
  DialogContent,
  EntityDialogFooter,
  EntityDialogHeader,
  Input,
  Switch,
  dialogShellClass,
} from "@compozy/ui";
import { CalendarClock } from "@compozy/ui/icons";
import { useId, useState } from "react";
import {
  followUpDeadline,
  followUpDate,
  type FollowUpItem,
  type CompanionFollowUps,
} from "../../../lib/companion-follow-ups";

interface EditorProps {
  item?: FollowUpItem;
  followUps: CompanionFollowUps;
  onClose: () => void;
}

export function CompanionFollowUpDialog({ item, followUps, onClose }: EditorProps) {
  const locale = useLocale();
  const dateId = useId();
  const [date, setDate] = useState(() => (item?.due_at ? new Date(item.due_at) : null));
  const [only, setOnly] = useState(item?.due_date_only ?? false);
  const [draft, setDraft] = useState({ title: "", reply: false, person: "", subject: "" });
  const disabled = followUps.busy || followUps.readOnly;
  const incomplete = draft.reply && !(draft.person.trim() && draft.subject.trim());
  const invalid = item ? !item.due_at && !date : !draft.title.trim() || incomplete;
  async function save() {
    if (disabled || invalid) return;
    const deadline = followUpDeadline(date, only);
    const reply = draft.reply
      ? {
          kind: "reply",
          owner: "third_party",
          person: draft.person.trim(),
          subject: draft.subject.trim(),
        }
      : {};
    const saved = await followUps.onAction(
      item
        ? { type: "update", id: item.id, body: date ? deadline : { clear_due: true } }
        : { type: "add", body: { title: draft.title.trim(), ...deadline, ...reply } }
    );
    if (saved) onClose();
  }
  return (
    <Dialog
      open
      onOpenChange={open => {
        if (!open) onClose();
      }}
    >
      <DialogContent
        unframed
        showCloseButton={false}
        className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
      >
        <EntityDialogHeader
          icon={CalendarClock}
          title={
            item
              ? m.session_background_follow_change({}, { locale })
              : m.session_background_follow_new({}, { locale })
          }
          description={item?.title}
          onClose={onClose}
        />
        <div className="flex flex-col gap-3 overflow-y-auto px-5 py-4 text-small-body">
          {!item && (
            <>
              <Input
                aria-label={m.session_background_follow_title({}, { locale })}
                placeholder={m.session_background_follow_title({}, { locale })}
                maxLength={500}
                value={draft.title}
                onChange={event => setDraft({ ...draft, title: event.target.value })}
              />
              <Label className="flex items-center justify-between gap-2">
                {m.session_background_follow_reply({}, { locale })}
                <Switch
                  aria-label={m.session_background_follow_reply({}, { locale })}
                  size="sm"
                  checked={draft.reply}
                  onCheckedChange={reply => setDraft({ ...draft, reply })}
                />
              </Label>
              {draft.reply && (
                <>
                  <Input
                    aria-label={m.session_background_follow_person({}, { locale })}
                    placeholder={m.session_background_follow_person({}, { locale })}
                    value={draft.person}
                    onChange={event => setDraft({ ...draft, person: event.target.value })}
                  />
                  <Input
                    aria-label={m.session_background_follow_subject({}, { locale })}
                    placeholder={m.session_background_follow_subject({}, { locale })}
                    value={draft.subject}
                    onChange={event => setDraft({ ...draft, subject: event.target.value })}
                  />
                </>
              )}
            </>
          )}
          <span id={dateId}>{m.session_background_follow_date({}, { locale })}</span>
          <DateTimePicker
            aria-labelledby={dateId}
            value={date}
            onValueChange={setDate}
            formatValue={
              only ? value => followUpDate(value.toISOString(), locale, true) : undefined
            }
          />
          <Label className="flex items-center justify-between gap-2">
            {m.session_background_follow_only({}, { locale })}
            <Switch
              aria-label={m.session_background_follow_only({}, { locale })}
              size="sm"
              checked={only}
              onCheckedChange={setOnly}
            />
          </Label>
          {followUps.saveFailed && (
            <p role="alert" className="text-destructive">
              {m.session_background_follow_save_error({}, { locale })}
            </p>
          )}
        </div>
        <EntityDialogFooter
          cancelLabel={m.session_background_cancel({}, { locale })}
          onCancel={onClose}
          onPrimary={() => void save()}
          primaryDisabled={invalid || disabled}
          primaryLabel={
            item
              ? m.session_background_follow_save({}, { locale })
              : m.session_background_follow_add({}, { locale })
          }
        />
      </DialogContent>
    </Dialog>
  );
}
