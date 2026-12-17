import {
  Button,
  Checkbox,
  ColorPicker,
  CommandSelect,
  HelpTip,
  Input,
  NativeSelect,
  Pill,
  Popover,
  PopoverContent,
  PopoverTrigger,
  RadioGroup,
  RadioGroupItem,
  SearchInput,
  cn,
} from "@compozy/ui";
import { Check, Plus, Settings2 } from "@compozy/ui/icons";
import { computerName, swatches } from "@/systems/session/mocks/session-labels.fixtures";
import { groupsOf, type Catalog, type Label } from "./model";
import { OPTION_ROW_CLASS } from "./move-helpers";
import { useAssignmentPicker } from "./hooks/use-assignment-picker";

export function LabelFields({
  book,
  label,
  onChange,
}: {
  book: Catalog;
  label: Label;
  onChange: (draft: Label) => void;
}) {
  return (
    <div className="flex min-w-0 flex-col gap-4 text-small-body">
      <label className="grid min-w-0 gap-1.5">
        Name
        <Input
          autoFocus
          placeholder="Label name"
          value={label.name}
          onChange={e => onChange({ ...label, name: e.target.value })}
        />
      </label>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span>Color</span>
        <div className="flex items-center gap-1">
          {swatches.map(hex => (
            <Button
              key={hex}
              type="button"
              variant="quiet"
              size="icon-xs"
              aria-label={"Use " + hex}
              aria-pressed={hex === label.color}
              onClick={() => onChange({ ...label, color: hex })}
            >
              <Pill.Dot
                color={hex}
                className={cn(
                  "size-3.5",
                  hex === label.color && "ring-1 ring-fg ring-offset-2 ring-offset-popover"
                )}
              />
            </Button>
          ))}
          <Popover>
            <PopoverTrigger
              type="button"
              render={<Button variant="outline" size="icon-xs" aria-label="Custom color" />}
            >
              <Plus />
            </PopoverTrigger>
            <PopoverContent className="w-60 space-y-3">
              <ColorPicker
                value={/^#[a-f\d]{6}$/i.test(label.color) ? label.color : swatches[0]!}
                onChange={color => onChange({ ...label, color })}
              />
              <Input
                aria-label="Hex color"
                value={label.color}
                onChange={e => onChange({ ...label, color: e.target.value })}
              />
            </PopoverContent>
          </Popover>
        </div>
      </div>
      <label className="flex items-center justify-between gap-2">
        Group
        <NativeSelect
          aria-label="Group"
          className="min-w-0 max-w-52 [&_select]:max-w-full"
          value={label.group}
          onChange={e => onChange({ ...label, group: e.target.value })}
        >
          {groupsOf(book).map(g => (
            <option key={g.id} value={g.id}>
              {g.name}
            </option>
          ))}
        </NativeSelect>
      </label>
      <div className="flex min-w-0 items-center justify-between gap-3 border-t border-line-soft pt-3 text-subtle">
        Preview
        <Pill form="hollow" size="md" className="min-w-0 shrink text-fg">
          <Pill.Dot color={label.color} />
          <span className="truncate">{label.name.trim() || "Label name"}</span>
        </Pill>
      </div>
    </div>
  );
}

function PickerChoiceList({ picker }: { picker: ReturnType<typeof useAssignmentPicker> }) {
  const {
    book,
    bulk,
    failure,
    visible,
    members,
    all,
    mixed,
    change,
    query,
    canCreate,
    begin,
    replacedGroups,
    changes,
    apply,
    targets,
    settings,
    host,
  } = picker;
  return (
    <>
      <div className="px-2 pb-2">
        <SearchInput
          ref={picker.search}
          containerClassName="w-full"
          aria-label="Search labels"
          placeholder="Search labels…"
          value={query}
          onChange={picker.setQuery}
          onKeyDown={e => {
            if (e.key === "Enter") {
              const item = visible[0];
              if (item && (!item.archived || all(item.id)))
                change([{ label: item, add: !all(item.id) }]);
              else if (canCreate) begin();
            }
          }}
        />
      </div>
      {failure && (
        <div
          role="alert"
          className="mx-2 flex items-center gap-2 rounded-md bg-surface-2 p-2 text-eyebrow"
        >
          {failure.text}
          <Button
            size="sm"
            variant="outline"
            onClick={() => apply(failure.changes, book, undefined, failure.id)}
          >
            Retry
          </Button>
        </div>
      )}
      <div
        inert={!!failure && bulk}
        className={cn("min-h-0 overflow-y-auto px-2", failure && bulk && "opacity-60")}
      >
        {groupsOf(book).map(group => {
          const items = visible.filter(l => l.group === group.id);
          const selected = book.labels.filter(l => l.group === group.id && members(l.id));
          const single = group.mode === "Single";
          if (!items.length) return null;
          const choices = items.map(l => (
            <label
              key={l.id}
              className={OPTION_ROW_CLASS}
              title={l.name}
              onKeyDown={e => {
                if (e.key !== "Enter" || (l.archived && !all(l.id))) return;
                e.preventDefault();
                change([{ label: l, add: single || !all(l.id) }]);
              }}
            >
              {single ? (
                <RadioGroupItem value={l.id} disabled={l.archived} />
              ) : (
                <Checkbox
                  checked={all(l.id)}
                  indeterminate={mixed(l.id)}
                  disabled={l.archived && mixed(l.id)}
                  onCheckedChange={checked => change([{ label: l, add: checked }])}
                />
              )}
              <Pill.Dot color={l.color} />
              <span className="min-w-0 flex-1 truncate">{l.name}</span>
              {mixed(l.id) && <span className="text-eyebrow text-subtle">Some</span>}
              {l.archived && <span className="text-eyebrow text-subtle">Archived</span>}
            </label>
          ));
          return (
            <section key={group.id} className="border-t border-line-soft py-1">
              {book.groups.length > 0 && (
                <div className="flex min-h-7 items-center gap-2 px-2 text-eyebrow text-subtle">
                  <span className="min-w-0 truncate font-medium text-fg-2">{group.name}</span>
                  {group.id && group.mode}
                  {single && selected.length > 0 && (
                    <Button
                      size="xs"
                      variant="quiet"
                      className="ml-auto"
                      onClick={() => change(selected.map(label => ({ label, add: false })))}
                    >
                      Clear
                    </Button>
                  )}
                </div>
              )}
              {single ? (
                <RadioGroup
                  className="gap-0"
                  aria-label={group.name}
                  value={selected.find(l => all(l.id))?.id ?? ""}
                  onValueChange={id => {
                    const label = items.find(l => l.id === id);
                    if (label) change([{ label, add: true }]);
                  }}
                >
                  {choices}
                </RadioGroup>
              ) : (
                choices
              )}
            </section>
          );
        })}
        {!visible.length && (
          <p className="px-2 py-4 text-small-body text-subtle">
            {query ? "No labels found." : "No labels yet."}
          </p>
        )}
      </div>
      <div className="flex flex-col gap-1 border-t border-line p-1.5">
        {canCreate && (
          <Button variant="quiet" size="sm" className="justify-start gap-2" onClick={begin}>
            <Plus />
            <span className="truncate">{query ? "Create “" + query + "”" : "New label"}</span>
          </Button>
        )}
        {bulk ? (
          <>
            {replacedGroups.length > 0 && (
              <p
                role="status"
                className="px-2 py-1 text-eyebrow text-muted-foreground wrap-anywhere"
              >
                Replaces current labels in {replacedGroups.map(g => g.name).join(", ")}.
              </p>
            )}
            <Button disabled={!changes.length || !!failure} onClick={() => apply(changes)}>
              <Check />
              Apply to {targets.length} sessions
            </Button>
          </>
        ) : (
          <Button
            variant="quiet"
            size="sm"
            className="justify-start gap-2 text-subtle"
            onClick={() => settings(host)}
          >
            <Settings2 />
            Manage labels
          </Button>
        )}
      </div>
    </>
  );
}

export function AssignmentPicker() {
  const picker = useAssignmentPicker();
  if (!picker.valid || !picker.first) return null;
  const { first, bulk, host, book, phone, targets, draft, error, announcement, requested } = picker;
  return (
    <CommandSelect
      open
      onOpenChange={(v, details) => {
        if (!v) {
          picker.close();
          if (details.reason === "escape-key")
            requestAnimationFrame(() => picker.anchor()?.focus());
        }
      }}
    >
      <PopoverContent
        anchor={picker.anchor}
        finalFocus={() => picker.anchor() ?? document.getElementById("session-search") ?? false}
        initialFocus={() => picker.search.current ?? true}
        side={bulk || phone ? "bottom" : "right"}
        align={phone ? "end" : "start"}
        sideOffset={8}
        className="flex max-h-[min(35rem,90dvh,var(--available-height))] w-[min(21rem,calc(100vw-1rem))] flex-col gap-0 overflow-hidden p-0"
        aria-label="Labels"
      >
        <div className="flex min-w-0 items-center justify-between gap-3 px-3 pt-3 pb-2 text-small-body">
          <div className="flex min-w-0 items-center gap-1">
            <strong className="truncate font-medium">
              {bulk ? targets.length + " top-level sessions" : first.session.name}
            </strong>
            {bulk && (
              <HelpTip label="About bulk label changes" side="bottom">
                In a single-selection group, your choice replaces the current label on each session.
                Other groups keep their labels.
              </HelpTip>
            )}
          </div>
          <span className="shrink-0 text-eyebrow text-subtle">{computerName(host)} · default</span>
        </div>
        {bulk && requested > targets.length && (
          <p className="px-3 pb-2 text-eyebrow text-subtle">
            {requested - targets.length}{" "}
            {requested - targets.length === 1 ? "child skipped" : "children skipped"}
          </p>
        )}
        {draft ? (
          <form
            className="min-h-0 overflow-auto p-4 pt-2"
            onSubmit={e => {
              e.preventDefault();
              picker.create();
            }}
          >
            <LabelFields
              label={draft}
              book={book}
              onChange={v => {
                picker.setDraft(v);
                picker.setError("");
              }}
            />
            {error && (
              <p className="mt-3 text-small-body text-destructive" role="alert">
                {error}
              </p>
            )}
            <div className="mt-4 flex justify-end gap-2">
              <Button type="button" variant="quiet" onClick={() => picker.setDraft(undefined)}>
                Cancel
              </Button>
              <Button type="submit">Create and apply</Button>
            </div>
          </form>
        ) : (
          <PickerChoiceList picker={picker} />
        )}
        <span aria-live="polite" className="sr-only">
          {announcement}
        </span>
      </PopoverContent>
    </CommandSelect>
  );
}
