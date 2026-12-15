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
import { computerName } from "@/systems/session/mocks/session-labels.fixtures";
import { useLabels } from "./workbench";
import type { Manager } from "./catalog";
import { LabelFields } from "./picker";

export function CatalogEditor({ manager: m }: { manager: Manager }) {
  const { s } = useLabels();
  const { draft, book } = m;
  if (!draft || m.readonly) return null;
  const close = () => {
    if (!m.saving) m.edit();
  };
  const profile = s.owner.endsWith("personal") ? "personal" : "default";
  const computer = computerName(s.owner.startsWith("omarchy") ? "omarchy" : "local");
  if (draft.kind === "delete") {
    const members = book.labels.filter(l => l.group === draft.value.id);
    return (
      <ConfirmDialog
        open
        icon={Trash2}
        title={"Delete " + draft.value.name + "?"}
        description={
          members.length +
          " " +
          (members.length === 1 ? "label moves" : "labels move") +
          " to Ungrouped on " +
          computer +
          ". Existing sessions keep their labels."
        }
        body={
          <div className="flex max-h-32 flex-wrap gap-1 overflow-auto">
            {members.map(l => (
              <Pill key={l.id} form="hollow">
                <Pill.Dot color={l.color} />
                {l.name}
              </Pill>
            ))}
          </div>
        }
        onOpenChange={v => {
          if (!v) close();
        }}
        onConfirm={m.submit}
        isPending={m.saving}
        confirmLabel="Delete group"
        cancelLabel="Cancel"
      />
    );
  }
  const editing = !!draft.value.id;
  const title = (editing ? "Edit " : "New ") + draft.kind;
  return (
    <Dialog
      open
      onOpenChange={v => {
        if (!v) close();
      }}
    >
      <DialogContent className="max-h-[90dvh] max-w-[min(26rem,calc(100vw-1.5rem))] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>
            {computer} · {profile}
          </DialogDescription>
        </DialogHeader>
        <form
          onSubmit={e => {
            e.preventDefault();
            m.submit();
          }}
          className="flex min-w-0 flex-col gap-5"
        >
          {draft.kind === "label" ? (
            <LabelFields
              label={draft.value}
              book={book}
              onChange={value => m.edit({ kind: "label", value })}
            />
          ) : (
            <>
              <label className="grid gap-1.5 text-small-body">
                Name
                <Input
                  autoFocus
                  placeholder="Group name"
                  value={draft.value.name}
                  onChange={e =>
                    m.edit({ kind: "group", value: { ...draft.value, name: e.target.value } })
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
                    m.edit({
                      kind: "group",
                      value: { ...draft.value, mode: value === "Single" ? "Single" : "Multiple" },
                    })
                  }
                >
                  {(["Single", "Multiple"] as const).map(mode => (
                    <label
                      key={mode}
                      className="flex flex-1 cursor-pointer items-center gap-2 rounded-md border border-line px-3 py-2 text-small-body hover:bg-surface-2 has-[[data-checked]]:bg-selected"
                    >
                      <RadioGroupItem value={mode} />
                      {mode}
                    </label>
                  ))}
                </RadioGroup>
              </div>
            </>
          )}
          {m.error && (
            <p role="alert" className="text-small-body text-destructive">
              {m.error}
            </p>
          )}
          {m.blocked.length > 0 && (
            <div role="alert" className="rounded-md bg-surface-2 p-3 text-small-body">
              <p className="font-medium">
                {m.blocked.length} {m.blocked.length === 1 ? "session has" : "sessions have"} more
                than one label in this group.
              </p>
              <p className="mt-1 mb-2 text-muted-foreground">
                Keep one value on each session, then try again.
              </p>
              {m.blocked.slice(0, 5).map(row => (
                <Button
                  key={row.id}
                  type="button"
                  size="sm"
                  variant="quiet"
                  className="w-full justify-between"
                  disabled={!!row.parent}
                  onClick={() => m.resolve(row)}
                >
                  <span className="truncate">{row.session.name}</span>
                  {row.parent ? "Make top-level first" : <ArrowRight />}
                </Button>
              ))}
            </div>
          )}
          <DialogFooter>
            <Button type="button" variant="quiet" onClick={close}>
              Cancel
            </Button>
            <Button type="submit" disabled={m.saving || m.stale}>
              {m.saving ? "Saving…" : editing ? "Save changes" : "Create " + draft.kind}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
