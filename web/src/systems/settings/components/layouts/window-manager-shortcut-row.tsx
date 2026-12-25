import * as m from "@compozy/i18n/messages/settings_layout";
import { useLocale } from "@compozy/i18n/react";
import { Archive, CircleOff, Plus, RotateCcw, TriangleAlert } from "@compozy/ui/icons";
import { useId } from "react";

import { Button, MonoId, Pill, TableCell, TableRow, cn } from "@compozy/ui";

import { ShortcutBindingKeys, CORE_SHORTCUT_SOURCE } from "@/systems/os";

import type { ShortcutTableRow } from "../../lib/window-manager-shortcut-rows";

export interface WindowManagerShortcutRowProps {
  row: ShortcutTableRow;
  recording: boolean;
  busy: boolean;
  /** The alias field for this command; the table owns its state. */
  aliasCell: React.ReactNode;
  /** Rendered under the row when this command is the one in conflict. */
  notice?: React.ReactNode;
  onRecord: (commandId: string, mode?: "alternate") => void;
  onReset: (commandId: string) => void;
}

const ROW_FLAG = {
  unbound: { glyph: CircleOff, tone: "text-destructive" },
  dormant: { glyph: TriangleAlert, tone: "text-warning" },
  retired: { glyph: Archive, tone: "text-muted-foreground" },
} as const;

/** State word + glyph, so the row never leans on tone alone to say what it is. */
function RowFlag({ kind, children }: { kind: keyof typeof ROW_FLAG; children: string }) {
  const Glyph = ROW_FLAG[kind].glyph;
  return (
    <span
      className={cn("inline-flex items-center gap-1 font-mono text-badge", ROW_FLAG[kind].tone)}
      data-testid={kind === "retired" ? "shortcut-retired-flag" : undefined}
    >
      <Glyph aria-hidden="true" className="size-3" />
      {children}
    </span>
  );
}

/** Unbound outranks dormant, which outranks shadowed; each tints the row once. */
function shortcutRowTint(row: ShortcutTableRow): string | undefined {
  if (row.unbound) return "bg-destructive-tint";
  if (row.dormantReason !== null || row.shadowedReason !== null) return "bg-warning-tint";
  return undefined;
}

function shortcutRowState(row: ShortcutTableRow, recording: boolean) {
  if (recording) return "recording";
  if (row.retired) return "retired";
  return row.overridden ? "custom" : "default";
}

function ShortcutChord({ row, recording }: { row: ShortcutTableRow; recording: boolean }) {
  const locale = useLocale();

  if (recording)
    return (
      <span className="text-form-label text-fg">
        {m.settings_layout_press_keys({}, { locale })}
      </span>
    );
  if (row.unbound)
    return <RowFlag kind="unbound">{m.settings_layout_unbound({}, { locale })}</RowFlag>;
  if (row.bindings.length === 0)
    return (
      <>
        <span aria-hidden="true">
          <ShortcutBindingKeys bindings={row.bindings} />
        </span>
        <span className="sr-only">{m.settings_layout_unbound({}, { locale })}</span>
      </>
    );
  return <ShortcutBindingKeys bindings={row.bindings} overridden={row.overridden} />;
}

function ShortcutBindingCell({
  row,
  recording,
  busy,
  onRecord,
}: Pick<WindowManagerShortcutRowProps, "row" | "recording" | "busy" | "onRecord">) {
  const locale = useLocale();
  const recorderId = useId();
  const chordId = `${recorderId}-chord`;

  return (
    <div className="flex flex-col items-start gap-1">
      <button
        aria-label={m.settings_layout_title_shortcut({ title: row.title }, { locale })}
        // The command and then what the chip shows: its keys, "unbound", or "Press keys…".
        aria-labelledby={`${recorderId} ${chordId}`}
        className={cn(
          "inline-flex min-h-control-compact shrink-0 items-center rounded-pill px-2.5",
          "bg-surface-2 transition-colors duration-base ease-out hover:bg-selected motion-reduce:transition-none",
          "focus-visible:outline-none focus-visible:shadow-focus-ring",
          "disabled:cursor-not-allowed disabled:opacity-60",
          // Listening for keys: the focus ring says the recorder has the keyboard.
          recording && "bg-selected shadow-focus-ring"
        )}
        data-testid={`shortcut-recorder-${row.commandId}`}
        disabled={busy || row.retired}
        id={recorderId}
        type="button"
        onClick={() => onRecord(row.commandId)}
      >
        <span className="contents" id={chordId}>
          <ShortcutChord recording={recording} row={row} />
        </span>
      </button>
      {row.retired ? (
        <>
          <RowFlag kind="retired">{m.settings_layout_retired({}, { locale })}</RowFlag>
          <p className="max-w-64 text-form-hint wrap-anywhere whitespace-normal text-muted-foreground">
            {m.settings_layout_this_action_was_retired_with_tabs_and_splits({}, { locale })}
          </p>
        </>
      ) : null}
      {row.dormantReason !== null ? (
        <>
          <RowFlag kind="dormant">{m.settings_layout_dormant({}, { locale })}</RowFlag>
          <p className="max-w-64 text-form-hint wrap-anywhere whitespace-normal text-muted-foreground">
            {row.dormantReason}
          </p>
        </>
      ) : null}
      {row.shadowedReason !== null ? (
        <p className="max-w-64 text-form-hint wrap-anywhere whitespace-normal text-warning">
          {row.shadowedReason}
        </p>
      ) : null}
    </div>
  );
}

function ShortcutSource({ row }: { row: ShortcutTableRow }) {
  if (row.source === CORE_SHORTCUT_SOURCE) {
    return <span className="text-form-label text-muted-foreground">{row.sourceLabel}</span>;
  }
  return (
    <Pill className="font-mono" size="xs" tone="info">
      {row.sourceLabel}
    </Pill>
  );
}

function ShortcutActions({
  row,
  busy,
  onRecord,
  onReset,
}: Pick<WindowManagerShortcutRowProps, "row" | "busy" | "onRecord" | "onReset">) {
  const locale = useLocale();

  return (
    <div className="inline-flex items-center gap-0.5">
      <Button
        aria-label={m.settings_layout_add_an_alternate_shortcut_for_title(
          { title: row.title },
          { locale }
        )}
        className={cn("pointer-coarse:size-10", row.retired && "invisible")}
        disabled={busy || row.retired}
        size="icon-xs"
        type="button"
        variant="ghost"
        onClick={() => onRecord(row.commandId, "alternate")}
      >
        <Plus aria-hidden="true" className="size-3" />
      </Button>
      <Button
        aria-label={
          row.retired
            ? m.settings_layout_remove_the_retired_shortcut_for_title(
                { title: row.title },
                { locale }
              )
            : m.settings_layout_reset_title_to_its_default_shortcut(
                { title: row.title },
                { locale }
              )
        }
        className={cn("pointer-coarse:size-10", !row.overridden && "invisible")}
        data-testid={`shortcut-reset-${row.commandId}`}
        disabled={!row.overridden || busy}
        size="icon-xs"
        type="button"
        variant="ghost"
        onClick={() => onReset(row.commandId)}
      >
        <RotateCcw aria-hidden="true" className="size-3" />
      </Button>
    </div>
  );
}

/**
 * One bindable command: what it is, what it answers to, and who contributed it.
 *
 * The chord chip is the recorder trigger and keeps that identity while
 * recording — it never swaps for a different control — so the operator's eye
 * stays where they clicked.
 */
export function WindowManagerShortcutRow({
  row,
  recording,
  busy,
  aliasCell,
  notice,
  onRecord,
  onReset,
}: WindowManagerShortcutRowProps) {
  return (
    <>
      <TableRow
        className={shortcutRowTint(row)}
        data-state={shortcutRowState(row, recording)}
        data-testid={`window-manager-shortcut-${row.commandId}`}
      >
        <TableCell className="py-2 align-top">
          <span className="block min-w-32 max-w-64 wrap-anywhere whitespace-normal text-small-body text-fg">
            {row.title}
          </span>
          <MonoId className="mt-0.5 block text-faint" value={row.commandId} preserveCase />
        </TableCell>

        <TableCell className="py-2 align-top">
          <ShortcutBindingCell busy={busy} onRecord={onRecord} recording={recording} row={row} />
        </TableCell>

        <TableCell className="py-2 align-top">{aliasCell}</TableCell>

        <TableCell className="py-2 align-top">
          <ShortcutSource row={row} />
        </TableCell>

        <TableCell className="py-2 text-end align-top">
          <ShortcutActions busy={busy} onRecord={onRecord} onReset={onReset} row={row} />
        </TableCell>
      </TableRow>
      {notice ? (
        <TableRow className="hover:bg-transparent">
          <TableCell className="pt-0 pb-3 wrap-anywhere whitespace-normal" colSpan={5}>
            {notice}
          </TableCell>
        </TableRow>
      ) : null}
    </>
  );
}
