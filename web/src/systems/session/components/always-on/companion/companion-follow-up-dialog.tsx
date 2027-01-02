import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import {
  DateTimePicker,
  Dialog,
  DialogContent,
  EntityDialogFooter,
  EntityDialogHeader,
  Field,
  FieldLabel,
  Input,
  Label,
  PillGroup,
  Switch,
  dialogShellClass,
} from "@compozy/ui";
import { CalendarClock } from "@compozy/ui/icons";
import { useId } from "react";
import { useFollowUpEditor } from "../../../hooks/use-follow-up-editor";
import {
  followUpHasSource,
  isWait,
  type FollowUpCloser,
} from "../../../lib/companion-follow-up-answer";
import {
  followUpDate,
  type CompanionFollowUps,
  type FollowUpItem,
} from "../../../lib/companion-follow-ups";
import { followUpSaveText } from "../../../lib/follow-up-save-text";

interface EditorProps {
  item?: FollowUpItem;
  followUps: CompanionFollowUps;
  onClose: () => void;
}

type Editor = ReturnType<typeof useFollowUpEditor>;

const CLOSER = {
  person: {
    label: m.session_background_follow_closes_me,
    hint: m.session_background_follow_hint_me,
  },
  approval: {
    label: m.session_background_follow_approval,
    hint: m.session_background_follow_hint_approval,
  },
  reply: {
    label: m.session_background_follow_answer,
    hint: m.session_background_follow_hint_answer,
  },
  item: {
    label: m.session_background_follow_file,
    hint: m.session_background_follow_hint_file,
  },
};

const WAITS: readonly FollowUpCloser[] = ["approval", "reply", "item"];
const ALL: readonly FollowUpCloser[] = ["person", ...WAITS];

/** The choices of a computer that does not keep what a wait expects. Each reply closes a wait. */
const WITHOUT_RULES: readonly FollowUpCloser[] = ["person", "reply"];

function Hint({ children }: { children: string }) {
  return <p className="text-small-body text-muted-foreground">{children}</p>;
}

/** The new value is on the screen, because another window changed it after the person did. */
function ChangedElsewhere({ shown }: { shown: boolean }) {
  const locale = useLocale();
  return (
    <p className="text-small-body text-fg empty:hidden" role="status">
      {shown ? m.session_background_follow_changed_elsewhere({}, { locale }) : null}
    </p>
  );
}

/** What closes the item. A person can also change this to a weaker type. */
function CloserField({
  editor,
  choices,
  hasSource,
}: {
  editor: Editor;
  choices: readonly FollowUpCloser[];
  hasSource: boolean;
}) {
  const locale = useLocale();
  const id = useId();
  const { closes } = editor.draft;
  return (
    <Field>
      <FieldLabel id={id}>{m.session_background_follow_closes({}, { locale })}</FieldLabel>
      <PillGroup
        aria-labelledby={id}
        className="flex-wrap"
        items={choices.map(value => ({ value, label: CLOSER[value].label({}, { locale }) }))}
        onChange={value => editor.change({ closes: value })}
        value={closes}
      />
      <ChangedElsewhere shown={editor.conflicts.closes} />
      <Hint>{CLOSER[closes].hint({}, { locale })}</Hint>
      {closes !== "person" && !hasSource ? (
        <Hint>{m.session_background_follow_no_source({}, { locale })}</Hint>
      ) : null}
    </Field>
  );
}

/** An older computer keeps only the simple reply, so the field gives its place to the reason. */
function WaitField({ editor, item }: { editor: Editor; item: FollowUpItem }) {
  const locale = useLocale();
  return item.expects ? (
    <CloserField editor={editor} choices={WAITS} hasSource={followUpHasSource(item)} />
  ) : (
    <Hint>{m.session_background_follow_update_computer({}, { locale })}</Hint>
  );
}

function NewFollowUpFields({
  editor,
  answerRules,
}: {
  editor: Editor;
  answerRules: boolean | undefined;
}) {
  const locale = useLocale();
  const id = useId();
  const { draft, change } = editor;
  return (
    <>
      <Field>
        <FieldLabel htmlFor={`${id}-title`}>
          {m.session_background_follow_title({}, { locale })}
        </FieldLabel>
        <Input
          id={`${id}-title`}
          maxLength={500}
          value={draft.title}
          onChange={event => change({ title: event.target.value })}
        />
      </Field>
      <CloserField editor={editor} choices={answerRules ? ALL : WITHOUT_RULES} hasSource={false} />
      {answerRules === false ? (
        <Hint>{m.session_background_follow_update_computer({}, { locale })}</Hint>
      ) : null}
      {draft.closes === "person" ? null : (
        <div className="grid gap-4 sm:grid-cols-2">
          <Field>
            <FieldLabel htmlFor={`${id}-person`}>
              {m.session_background_follow_person({}, { locale })}
            </FieldLabel>
            <Input
              id={`${id}-person`}
              value={draft.person}
              onChange={event => change({ person: event.target.value })}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`${id}-subject`}>
              {draft.closes === "item"
                ? m.session_background_follow_file_name({}, { locale })
                : m.session_background_follow_subject({}, { locale })}
            </FieldLabel>
            <Input
              id={`${id}-subject`}
              value={draft.subject}
              onChange={event => change({ subject: event.target.value })}
            />
          </Field>
        </div>
      )}
    </>
  );
}

function DeadlineFields({ editor }: { editor: Editor }) {
  const locale = useLocale();
  const id = useId();
  const { draft, change } = editor;
  return (
    <>
      <Field>
        <FieldLabel id={id}>{m.session_background_follow_date({}, { locale })}</FieldLabel>
        <DateTimePicker
          aria-labelledby={id}
          value={draft.date}
          onValueChange={date => change({ date })}
          formatValue={
            draft.dateOnly ? value => followUpDate(value.toISOString(), locale, true) : undefined
          }
        />
        <ChangedElsewhere shown={editor.conflicts.deadline} />
      </Field>
      <Label className="flex items-center justify-between gap-2">
        {m.session_background_follow_only({}, { locale })}
        <Switch
          aria-label={m.session_background_follow_only({}, { locale })}
          size="sm"
          checked={draft.dateOnly}
          onCheckedChange={dateOnly => change({ dateOnly })}
        />
      </Label>
    </>
  );
}

export function CompanionFollowUpDialog({ item, followUps, onClose }: EditorProps) {
  const locale = useLocale();
  const editor = useFollowUpEditor(followUps, onClose, item);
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
              ? m.session_background_follow_change_title({}, { locale })
              : m.session_background_follow_new({}, { locale })
          }
          description={item?.title}
          onClose={onClose}
        />
        <div className="flex flex-col gap-4 overflow-y-auto px-5 py-4 text-small-body">
          {item ? null : <NewFollowUpFields editor={editor} answerRules={followUps.answerRules} />}
          {item && isWait(item) ? <WaitField editor={editor} item={item} /> : null}
          <DeadlineFields editor={editor} />
          {editor.failure && (
            <p role="alert" className="text-destructive">
              {followUpSaveText(editor.failure, editor.repeatable, locale)}
            </p>
          )}
        </div>
        <EntityDialogFooter
          cancelLabel={m.session_background_cancel({}, { locale })}
          onCancel={onClose}
          onPrimary={() => void editor.save()}
          primaryDisabled={editor.disabled}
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
