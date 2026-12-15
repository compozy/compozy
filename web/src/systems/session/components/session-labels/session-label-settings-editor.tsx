import {
  Button,
  ConfirmDialog,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  HelpTip,
  Input,
  Pill,
  RadioGroup,
  RadioGroupItem,
} from "@compozy/ui";
import { ArrowRight, Trash2 } from "@compozy/ui/icons";

import type {
  SessionLabelGroupMode,
  SessionLabelGroupPayload,
  SessionLabelPayload,
} from "../../lib/session-labels-types";
import { SessionLabelFields, type SessionLabelDraft } from "./session-label-fields";

export type SessionLabelSettingsDraft =
  | { kind: "label"; value: SessionLabelDraft }
  | {
      kind: "group";
      value: { id?: string; name: string; mode: SessionLabelGroupMode };
    }
  | { kind: "delete"; value: SessionLabelGroupPayload };

export interface SessionLabelConflictInfo {
  count: number;
  sessionIds: readonly string[];
}

export interface SessionLabelSettingsEditorProps {
  draft: SessionLabelSettingsDraft | null;
  groups: readonly SessionLabelGroupPayload[];
  labels: readonly SessionLabelPayload[];
  computerName: string;
  profileName: string;
  readonly: boolean;
  saving: boolean;
  stale: boolean;
  error: string;
  conflict: SessionLabelConflictInfo | null;
  onChangeDraft: (draft: SessionLabelSettingsDraft | null) => void;
  onSubmit: () => void;
  onOpenConflictSession?: (sessionId: string) => void;
}

/**
 * Dialogs for Settings → Labels: Create/Edit label, Create/Edit group (with inline conflict links),
 * and Delete group confirmation (`_uiux.md` §A).
 */
export function SessionLabelSettingsEditor({
  draft,
  groups,
  labels,
  computerName,
  profileName,
  readonly,
  saving,
  stale,
  error,
  conflict,
  onChangeDraft,
  onSubmit,
  onOpenConflictSession,
}: SessionLabelSettingsEditorProps) {
  if (!draft || readonly) return null;

  const close = () => {
    if (!saving) onChangeDraft(null);
  };

  if (draft.kind === "delete") {
    const members = labels.filter(label => label.group_id === draft.value.id);
    return (
      <ConfirmDialog
        open
        icon={Trash2}
        title={`Delete ${draft.value.name}?`}
        description={`${members.length} ${members.length === 1 ? "label moves" : "labels move"} to Ungrouped on ${computerName}. Existing sessions keep their labels.`}
        body={
          members.length > 0 ? (
            <div className="flex max-h-32 flex-wrap gap-1 overflow-auto">
              {members.map(label => (
                <Pill key={label.id} form="hollow">
                  <Pill.Dot color={label.color} />
                  {label.name}
                </Pill>
              ))}
            </div>
          ) : undefined
        }
        onOpenChange={open => {
          if (!open) close();
        }}
        onConfirm={onSubmit}
        isPending={saving}
        confirmLabel="Delete group"
        cancelLabel="Cancel"
      />
    );
  }

  const editing = Boolean(draft.value.id);
  const title = `${editing ? "Edit" : "New"} ${draft.kind}`;

  return (
    <Dialog
      open
      onOpenChange={open => {
        if (!open) close();
      }}
    >
      <DialogContent className="max-h-[90dvh] max-w-[min(26rem,calc(100vw-1.5rem))] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>
            {computerName} · {profileName}
          </DialogDescription>
        </DialogHeader>
        <form
          onSubmit={event => {
            event.preventDefault();
            onSubmit();
          }}
          className="flex min-w-0 flex-col gap-5"
        >
          {draft.kind === "label" ? (
            <SessionLabelFields
              draft={draft.value}
              groups={groups}
              disabled={saving}
              onChange={value => onChangeDraft({ kind: "label", value })}
            />
          ) : (
            <>
              <label className="grid gap-1.5 text-small-body">
                Name
                <Input
                  autoFocus
                  disabled={saving}
                  placeholder="Group name"
                  value={draft.value.name}
                  onChange={event =>
                    onChangeDraft({
                      kind: "group",
                      value: { ...draft.value, name: event.target.value },
                    })
                  }
                />
              </label>
              <div className="grid gap-1.5">
                <div className="flex items-center gap-1 text-small-body">
                  Selection
                  <HelpTip label="About group selection">
                    Single allows one label per session and can define Kanban columns. Multiple lets
                    you choose several labels.
                  </HelpTip>
                </div>
                <RadioGroup
                  className="flex gap-2"
                  aria-label="Selection"
                  value={draft.value.mode}
                  onValueChange={value =>
                    onChangeDraft({
                      kind: "group",
                      value: {
                        ...draft.value,
                        mode: value === "single" ? "single" : "multiple",
                      },
                    })
                  }
                >
                  {(
                    [
                      ["single", "Single"],
                      ["multiple", "Multiple"],
                    ] as const
                  ).map(([mode, label]) => (
                    <label
                      key={mode}
                      className="flex flex-1 cursor-pointer items-center gap-2 rounded-md border border-line px-3 py-2 text-small-body hover:bg-surface-2 has-[[data-checked]]:bg-selected"
                    >
                      <RadioGroupItem value={mode} disabled={saving} />
                      {label}
                    </label>
                  ))}
                </RadioGroup>
              </div>
            </>
          )}

          {error && !(conflict && conflict.count > 0) ? (
            <p role="alert" className="text-small-body text-destructive">
              {error}
            </p>
          ) : null}

          {conflict && conflict.count > 0 ? (
            <div
              role="alert"
              data-testid="session-label-settings-conflict"
              className="rounded-md bg-surface-2 p-3 text-small-body"
            >
              <p className="font-medium">
                {conflict.count} {conflict.count === 1 ? "session has" : "sessions have"} more than
                one label in this group.
              </p>
              <p className="mt-1 mb-2 text-muted-foreground">
                Keep one value on each session, then try again.
              </p>
              {conflict.sessionIds.slice(0, 5).map(sessionId => (
                <Button
                  key={sessionId}
                  type="button"
                  size="sm"
                  variant="quiet"
                  className="w-full justify-between"
                  disabled={!onOpenConflictSession}
                  onClick={() => onOpenConflictSession?.(sessionId)}
                >
                  <span className="truncate font-mono text-eyebrow">{sessionId}</span>
                  <ArrowRight />
                </Button>
              ))}
            </div>
          ) : null}

          <DialogFooter>
            <Button type="button" variant="quiet" disabled={saving} onClick={close}>
              Cancel
            </Button>
            <Button type="submit" disabled={saving || stale}>
              {saving ? "Saving…" : editing ? "Save changes" : `Create ${draft.kind}`}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
