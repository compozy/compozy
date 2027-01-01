import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
/**
 * The terminal catalog's live half.
 *
 * Only attached terminals hold a WebSocket, so this stream is what keeps the
 * tab strip, the dock badge and the list honest without one. It is workspace-
 * and profile-scoped, and a profile switch rebinds it exactly as the desktop
 * stream rebinds its own key.
 */

import { z } from "zod";

import { computerApiPath, type ComputerId } from "@/lib/api-client";

import type { TerminalInfo } from "../types";
import { terminalRun } from "./terminal-run";
import {
  terminalExitSchema,
  terminalInfoSchema,
  terminalModeSchema,
} from "./terminal-contract-schema";

export const TERMINAL_CATALOG_EVENTS = [
  "terminal.snapshot",
  "terminal.created",
  "terminal.closed",
  "terminal.deleted",
  "terminal.title_changed",
  "terminal.mode_changed",
  "terminal.updated",
] as const;

/** Tells that the pending input requests of a scope changed. It carries no request. */
export const TERMINAL_INPUT_CHANGED_EVENT = "terminal.input_changed";

export const TERMINAL_STREAM_EVENTS = [
  ...TERMINAL_CATALOG_EVENTS,
  "terminal.recording_started",
  "terminal.recording_stopped",
] as const;

export type TerminalCatalogEventName = (typeof TERMINAL_CATALOG_EVENTS)[number];

export class TerminalCatalogProtocolError extends Error {
  constructor() {
    super(
      m.terminal_the_daemon_returned_an_invalid_terminal_catalog_event({}, { locale: getLocale() })
    );
    this.name = "TerminalCatalogProtocolError";
  }
}

/** One catalog stream is always owned by exactly one profile. */
export function terminalCatalogStreamPath(
  workspaceId: string,
  profile: string,
  computerId?: ComputerId
): string {
  const query = new URLSearchParams({
    profile,
    include_context: "true",
    include_cleanup: "true",
    include_run: "true",
  });
  return computerApiPath(
    computerId,
    `/api/workspaces/${encodeURIComponent(workspaceId)}/terminals/stream?${query.toString()}`
  );
}

// `reset` marks the aggregate stream's fence snapshot (expired or foreign cursor).
const snapshotSchema = z.strictObject({
  terminals: z.array(terminalInfoSchema),
  reset: z.boolean().optional(),
});
const terminalRowSchema = z.strictObject({ terminal: terminalInfoSchema });
// Close and delete events name the terminal's workspace and profile.
const ownerFields = { workspace_id: z.string().optional(), profile_id: z.string().optional() };
const closedSchema = z.strictObject({
  terminal_id: z.string(),
  exit: terminalExitSchema.nullable(),
  cause: z.string().optional(),
  run: z.number().int().positive().optional(),
  ...ownerFields,
});
const deletedSchema = z.strictObject({ terminal_id: z.string(), ...ownerFields });
const titleChangedSchema = z.strictObject({ terminal_id: z.string(), title: z.string() });
const modeChangedSchema = z.strictObject({ terminal_id: z.string(), mode: terminalModeSchema });
export type TerminalCatalogEvent =
  | { name: "terminal.snapshot"; terminals: TerminalInfo[] }
  | { name: "terminal.created"; terminal: TerminalInfo }
  | { name: "terminal.updated"; terminal: TerminalInfo }
  | { name: "terminal.closed"; terminalId: string; exit: TerminalInfo["exit"]; run?: number }
  | { name: "terminal.deleted"; terminalId: string }
  | { name: "terminal.title_changed"; terminalId: string; title: string }
  | { name: "terminal.mode_changed"; terminalId: string; mode: TerminalInfo["mode"] };

/**
 * Parses a catalog list frame. Recording frames are subscribed on the same
 * socket but owned by `terminal-recording-state` — they are not catalog rows.
 */
export function parseTerminalCatalogEvent(name: string, raw: unknown): TerminalCatalogEvent | null {
  switch (name) {
    case "terminal.snapshot": {
      const parsed = parseKnownCatalogEvent(snapshotSchema, raw);
      return { name, terminals: parsed.terminals };
    }
    case "terminal.created":
    case "terminal.updated": {
      const parsed = parseKnownCatalogEvent(terminalRowSchema, raw);
      return { name, terminal: parsed.terminal };
    }
    case "terminal.closed": {
      const parsed = parseKnownCatalogEvent(closedSchema, raw);
      const closed = { name, terminalId: parsed.terminal_id, exit: parsed.exit } as const;
      return parsed.run === undefined ? closed : { ...closed, run: parsed.run };
    }
    case "terminal.deleted": {
      const parsed = parseKnownCatalogEvent(deletedSchema, raw);
      return { name, terminalId: parsed.terminal_id };
    }
    case "terminal.title_changed": {
      const parsed = parseKnownCatalogEvent(titleChangedSchema, raw);
      return { name, terminalId: parsed.terminal_id, title: parsed.title };
    }
    case "terminal.mode_changed": {
      const parsed = parseKnownCatalogEvent(modeChangedSchema, raw);
      return { name, terminalId: parsed.terminal_id, mode: parsed.mode };
    }
    default:
      return null;
  }
}

function parseKnownCatalogEvent<Result>(schema: z.ZodType<Result>, raw: unknown): Result {
  const parsed = schema.safeParse(raw);
  if (!parsed.success) throw new TerminalCatalogProtocolError();
  return parsed.data;
}

/**
 * Folds one event into the cached list.
 *
 * A snapshot replaces the list outright — the daemon sends one when the cursor
 * is older than the retained window, and merging into a stale list there would
 * keep terminals the server no longer lists. Everything else patches in place,
 * preserving the server's order.
 */
export function reconcileTerminalCatalog(
  current: TerminalInfo[] | undefined,
  event: TerminalCatalogEvent
): TerminalInfo[] {
  const terminals = current ?? [];
  switch (event.name) {
    case "terminal.snapshot":
      return event.terminals;
    case "terminal.created": {
      const index = terminals.findIndex(terminal => terminal.id === event.terminal.id);
      if (index >= 0) {
        const next = [...terminals];
        next[index] = event.terminal;
        return next;
      }
      return [...terminals, event.terminal];
    }
    case "terminal.updated":
      // An update never revives a row that the list already dropped.
      return patch(terminals, event.terminal.id, () => event.terminal);
    case "terminal.closed":
      // An ended terminal stays listed and readable through its exit retention;
      // dropping it here would hide a screen the person can still scroll.
      return patch(terminals, event.terminalId, terminal =>
        // The end of an earlier run can arrive after the answer to Run again.
        event.run !== undefined && event.run < terminalRun(terminal)
          ? terminal
          : { ...terminal, state: "exited", exit: event.exit ?? terminal.exit ?? null }
      );
    case "terminal.deleted":
      // Past its exit retention: the daemon no longer lists it.
      return terminals.filter(terminal => terminal.id !== event.terminalId);
    case "terminal.title_changed":
      return patch(terminals, event.terminalId, terminal => ({
        ...terminal,
        title: event.title,
      }));
    case "terminal.mode_changed":
      return patch(terminals, event.terminalId, terminal => ({ ...terminal, mode: event.mode }));
  }
}

/** Replaces only one owner's rows inside an all-profiles catalog snapshot. */
export function reconcileTerminalProfileSnapshot(
  current: TerminalInfo[] | undefined,
  profile: string,
  terminals: readonly TerminalInfo[]
): TerminalInfo[] {
  const replacement = terminals.filter(terminal => terminal.profile_name === profile);
  if (!current) return [...replacement];

  const next: TerminalInfo[] = [];
  let inserted = false;
  for (const terminal of current) {
    if (terminal.profile_name !== profile) {
      next.push(terminal);
      continue;
    }
    if (!inserted) {
      next.push(...replacement);
      inserted = true;
    }
  }
  if (!inserted) next.push(...replacement);
  return next;
}

function patch(
  terminals: TerminalInfo[],
  terminalId: string,
  update: (terminal: TerminalInfo) => TerminalInfo
): TerminalInfo[] {
  const index = terminals.findIndex(terminal => terminal.id === terminalId);
  if (index < 0) return terminals;
  const next = [...terminals];
  next[index] = update(terminals[index]);
  return next;
}
