import { useState } from "react";
import { ConfirmDialog, Input, NativeSelect } from "@compozy/ui";
import { computerName } from "@/systems/session/mocks/session-labels.fixtures";
import { useLabels } from "./workbench";
import type { Entry } from "./model";

function buildSessionDialogCopy(input: {
  newSession: boolean;
  move: boolean;
  source: Entry;
  destination: "local" | "omarchy";
  canEditDestination: boolean;
  value: string;
}) {
  const { newSession, move, source, destination, canEditDestination, value } = input;
  if (newSession) {
    return {
      title: "New session",
      description: "What should the agent work on?",
      note: undefined,
      error: undefined,
      confirmLabel: "Start session",
      confirmDisabled: !value.trim(),
    };
  }
  if (move) {
    return {
      title: "Move under another session",
      description: "Choose the session “" + source.session.name + "” moves under.",
      note: source.labels.length
        ? "The session follows its parent’s labels until you make it top-level again."
        : undefined,
      error: undefined,
      confirmLabel: "Move under",
      confirmDisabled: !value.trim(),
    };
  }
  return {
    title: "Move to " + computerName(destination) + "?",
    description: "A separate copy opens on " + computerName(destination) + ".",
    note: source.labels.length
      ? "Labels stay with the original session on " + computerName(source.computer) + "."
      : undefined,
    error: canEditDestination ? undefined : "The destination is offline.",
    confirmLabel: "Move to computer",
    confirmDisabled: !canEditDestination,
  };
}

function buildCopiedSessionEntry(
  source: Entry,
  computer: "local" | "omarchy",
  newSession: boolean,
  value: string
): Entry {
  const id = crypto.randomUUID();
  const now = new Date().toISOString();
  return {
    ...source,
    id,
    computer,
    labels: [],
    parent: undefined,
    pinned: false,
    shelf: "active",
    session: {
      ...source.session,
      id,
      computerId: computer,
      name: newSession ? value : source.session.name,
      board_column: "working",
      badge: "running",
      archived_at: null,
      later: null,
      updated_at: now,
      created_at: now,
    },
    ...(newSession ? { prompt: value, reply: "I’m reviewing the project." } : {}),
  };
}

function SessionDialogBody({
  newSession,
  move,
  value,
  possible,
  onChange,
}: {
  newSession: boolean;
  move: boolean;
  value: string;
  possible: Entry[];
  onChange: (next: string) => void;
}) {
  if (newSession) {
    return (
      <Input value={value} aria-label="First message" onChange={e => onChange(e.target.value)} />
    );
  }
  if (!move) return null;
  return (
    <NativeSelect
      aria-label="Parent session"
      value={value}
      onChange={e => onChange(e.target.value)}
    >
      <option value="">
        {possible.length ? "Choose a session" : "No other top-level sessions in this project"}
      </option>
      {possible.map(r => (
        <option value={r.id} key={r.id}>
          {r.session.name}
        </option>
      ))}
    </NativeSelect>
  );
}

export function SessionDialog() {
  const { s, patch, canEdit } = useLabels();
  const source = s.rows.find(r => r.id === s.request?.id) ?? s.rows[0]!;
  const [value, setValue] = useState("");
  const newSession = s.request?.kind === "new";
  const move = s.request?.kind === "move";
  const destination = source.computer === "local" ? "omarchy" : "local";
  const possible = s.rows.filter(
    r =>
      r.id !== source.id &&
      r.computer === source.computer &&
      !r.parent &&
      r.shelf === "active" &&
      r.session.workspace_id === source.session.workspace_id
  );
  const copy = buildSessionDialogCopy({
    newSession,
    move,
    source,
    destination,
    canEditDestination: canEdit(destination),
    value,
  });
  function confirm() {
    if (move) {
      if (!possible.some(r => r.id === value)) return;
      patch({
        rows: s.rows.map(r => (r.id === source.id ? { ...r, parent: value, pinned: false } : r)),
        expanded: [...s.expanded, value],
        openRosters: s.openRosters.filter(id => id !== value),
        request: undefined,
      });
      return;
    }
    const computer = newSession ? (s.scope === "omarchy" ? "omarchy" : "local") : destination;
    if (!canEdit(computer)) return;
    const row = buildCopiedSessionEntry(source, computer, newSession, value);
    patch({
      request: undefined,
      rows: [row, ...s.rows],
      current: row.id,
      scope: s.scope === "all" ? "all" : computer,
      screen: "list",
      shelf: "active",
      filters: [],
      query: "",
      project: "",
      notice: newSession
        ? undefined
        : { text: "Session copied to " + computerName(computer) + " without labels." },
    });
  }
  return (
    <ConfirmDialog
      open
      tone="neutral"
      title={copy.title}
      description={copy.description}
      body={
        newSession || move ? (
          <SessionDialogBody
            newSession={newSession}
            move={move}
            value={value}
            possible={possible}
            onChange={setValue}
          />
        ) : undefined
      }
      note={copy.note}
      error={copy.error}
      cancelLabel="Cancel"
      confirmLabel={copy.confirmLabel}
      confirmButtonProps={{ disabled: copy.confirmDisabled }}
      onOpenChange={next => {
        if (!next) patch({ request: undefined });
      }}
      onConfirm={confirm}
    />
  );
}
