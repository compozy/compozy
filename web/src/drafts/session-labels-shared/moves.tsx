import { useEffect } from "react";
import {
  Button,
  ConfirmDialog,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Pill,
} from "@compozy/ui";
import { ArrowRightLeft, Check } from "@compozy/ui/icons";
import { computerName } from "@/systems/session/mocks/session-labels.fixtures";
import {
  applyChange,
  facets,
  matches,
  validateLabel,
  type Entry,
  type Facet,
  type Machine,
} from "./model";
import { focusBoardCard, proposed, requestMove } from "./move-helpers";
import { useLabels } from "./workbench";

export function MoveMenu({ row, group, band }: { row: Entry; group: Facet; band?: Machine }) {
  const wb = useLabels();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={"Move " + row.session.name + " to another column"}
        render={<Button variant="quiet" size="icon-xs" title="Move to column" />}
      >
        <ArrowRightLeft />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-52">
        {[...group.options, undefined].map(option => {
          const dest = { group, option, band };
          const { move, hint } = proposed(row, dest, wb);
          return (
            <DropdownMenuItem
              key={option?.label.id ?? "missing"}
              disabled={!move}
              title={hint}
              onClick={() => requestMove(wb, row, dest)}
            >
              {option && <Pill.Dot color={option.label.color} />}
              {option?.label.name ?? "No " + group.group.name}
              {move?.create && <span className="ml-auto text-eyebrow text-subtle">Create…</span>}
              {hint === "Already here" && <Check className="ml-auto" />}
            </DropdownMenuItem>
          );
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export function BoardTransaction() {
  const { s, set, patch } = useLabels();
  const confirmation = s.confirm;
  const row = s.rows.find(r => r.id === confirmation?.id);
  const label = confirmation?.label;
  const pending = s.pending;

  // Simulated acknowledgement. Neither the counts nor the tree moves before the owner answers.
  useEffect(() => {
    if (!pending) return;
    const newId = crypto.randomUUID();
    const timer = window.setTimeout(() => {
      set(prev => {
        if (prev.pending !== pending) return prev;
        const target = prev.rows.find(r => r.id === pending.id);
        const host = target?.computer;
        const book = host && prev.books[host];
        const group = book?.groups.find(g => g.id === pending.group);
        if (
          !target ||
          !host ||
          !book ||
          target.parent ||
          prev.viewer ||
          group?.mode !== "Single" ||
          (host === "omarchy" && prev.offline)
        ) {
          return {
            ...prev,
            pending: undefined,
            notice: { text: "This session can no longer be moved. Its labels are unchanged." },
          };
        }
        const value =
          pending.create && pending.label
            ? { ...pending.label, id: newId, group: pending.group }
            : pending.label;
        if (
          value &&
          (pending.create
            ? validateLabel(value, book)
            : !book.labels.some(l => l.id === value.id && !l.archived && l.group === pending.group))
        ) {
          return {
            ...prev,
            pending: undefined,
            notice: { text: "The destination changed. Choose a column again." },
          };
        }
        const next = pending.create && value ? { ...book, labels: [...book.labels, value] } : book;
        const books = { ...prev.books, [host]: next };
        if (prev.scenario === "rollback" || (prev.scenario === "partial-move" && pending.create)) {
          const retry = () =>
            set(latest => ({
              ...latest,
              notice: undefined,
              pending: { ...pending, label: value, create: false },
            }));
          const text = pending.create
            ? value?.name + " was created on " + computerName(host) + ". The session did not move."
            : target.session.name +
              " stayed in its original column. The label changed in another window.";
          return {
            ...prev,
            books,
            scenario: "recovered",
            pending: undefined,
            notice: { text, retry, action: "Retry move" },
          };
        }
        const labels = value
          ? applyChange(target.labels, { label: value, add: true }, next)
          : target.labels.filter(
              id => !next.labels.some(l => l.group === pending.group && l.id === id)
            );
        const updated = { ...target, labels };
        const hidden = !matches(
          updated,
          facets(books, prev.scope === "all" ? ["local", "omarchy"] : [prev.scope]),
          prev.filters
        );
        const text =
          target.session.name +
          (value ? " moved to " + value.name : " has no " + group.name) +
          " on " +
          computerName(host) +
          "." +
          (hidden ? " Hidden by your filters." : "");
        return {
          ...prev,
          books,
          pending: undefined,
          notice: { text },
          rows: prev.rows.map(r => (r.id === updated.id ? updated : r)),
        };
      });
      focusBoardCard(pending.id, pending.sourceId);
    }, 450);
    return () => window.clearTimeout(timer);
  }, [pending, set]);
  if (!confirmation || !row || !label || s.viewer || (s.offline && row.computer === "omarchy"))
    return null;
  const group = s.books[row.computer].groups.find(g => g.id === confirmation.group);
  return (
    <ConfirmDialog
      open
      tone="neutral"
      icon={ArrowRightLeft}
      title={
        "Create " + label.name + " on " + computerName(row.computer) + " and move this session?"
      }
      description={"“" + row.session.name + "” stays where it is until both changes succeed."}
      body={
        <div className="flex items-center justify-between gap-2 text-small-body">
          <span>{group?.name} · Single</span>
          <Pill size="md" form="hollow">
            <Pill.Dot color={label.color} />
            {label.name}
          </Pill>
        </div>
      }
      confirmLabel="Create and move"
      cancelLabel="Cancel"
      onConfirm={() => patch({ pending: confirmation, confirm: undefined })}
      onOpenChange={v => {
        if (!v) {
          patch({ confirm: undefined });
          focusBoardCard(row.id);
        }
      }}
    />
  );
}
