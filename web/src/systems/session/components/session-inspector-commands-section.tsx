import { useState } from "react";
import {
  Button,
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  FieldError,
  Input,
  Spinner,
} from "@compozy/ui";

import { SessionApiError } from "../adapters/session-api-errors";
import { useInvokeSessionCommand } from "../hooks/use-invoke-session-command";
import { hasActivePrompt } from "../lib/session-running";
import type { SessionCommandPayload, SessionCommandsResponse, SessionPayload } from "../types";
import {
  SessionInspectorEmpty,
  SessionInspectorSection,
  SessionInspectorSectionHead,
} from "./session-inspector-section";

const LANE_LABEL: Record<string, string> = {
  builtin: "Built-in",
  agent: "Agent",
  skill: "Skill",
};

const LANE_ORDER = ["agent", "builtin", "skill"] as const;

interface CommandRowProps {
  command: SessionCommandPayload;
  args: string;
  pending: boolean;
  receipt?: string;
  error?: string;
  /** The daemon refused this row as unadvertised; the operator may still opt in. */
  unadvertised: boolean;
  /** A turn is running or the session cannot take a command; Run stays inert. */
  runnable: boolean;
  onArgsChange: (value: string) => void;
  onRun: () => void;
  onSendAnyway: () => void;
}

function CommandRow({
  command,
  args,
  pending,
  receipt,
  error,
  unadvertised,
  runnable,
  onArgsChange,
  onRun,
  onSendAnyway,
}: CommandRowProps) {
  const isAgentCommand = command.lane === "agent" && command.available;
  const canRun = isAgentCommand && runnable;
  return (
    <li
      className="flex flex-col gap-1.5 rounded-lg border border-line-soft bg-sunken px-2.5 py-2"
      data-testid={`session-inspector-command-${command.canonical_token}`}
    >
      <div className="flex min-w-0 items-baseline gap-2">
        <span className="truncate font-mono text-mono-id text-fg">{command.canonical_token}</span>
        <span className="ml-auto shrink-0 text-mono-id uppercase tracking-wide text-faint">
          {LANE_LABEL[command.lane] ?? command.lane}
        </span>
      </div>
      {command.description ? (
        <p className="text-small-body text-muted-foreground">{command.description}</p>
      ) : null}
      {command.input_hint ? (
        <Input
          aria-label={`${command.canonical_token} arguments`}
          disabled={!canRun || pending}
          onChange={event => onArgsChange(event.target.value)}
          placeholder={command.input_hint}
          value={args}
        />
      ) : null}
      {!command.available ? (
        <p className="text-small-body text-subtle">
          {command.unavailable_reason?.trim() || "Not available right now."}
        </p>
      ) : null}
      {isAgentCommand ? (
        <div className="flex items-center gap-2">
          <Button
            aria-busy={pending}
            disabled={!canRun || pending}
            onClick={onRun}
            size="sm"
            type="button"
            variant="secondary"
          >
            {pending ? <Spinner aria-hidden="true" className="size-3" /> : null}
            Run
          </Button>
          {unadvertised ? (
            <Button
              data-testid="session-command-send-anyway"
              disabled={pending}
              onClick={onSendAnyway}
              size="sm"
              type="button"
              variant="quiet"
            >
              Send anyway…
            </Button>
          ) : null}
          {receipt ? (
            <span
              className="text-small-body text-muted-foreground"
              data-testid="session-command-receipt"
            >
              {receipt}
            </span>
          ) : null}
        </div>
      ) : null}
      {error ? <FieldError data-testid="session-command-error">{error}</FieldError> : null}
    </li>
  );
}

function receiptLabel(advertised: boolean, turnId: string): string {
  if (!advertised) return "Sent (not advertised)";
  return turnId ? `Accepted · turn ${turnId}` : "Accepted";
}

function SessionInspectorCommandsControl({
  workspaceId,
  sessionId,
  catalog,
  loading,
  runnable,
}: {
  workspaceId: string;
  sessionId: string;
  catalog?: SessionCommandsResponse;
  loading: boolean;
  runnable: boolean;
}) {
  const invoke = useInvokeSessionCommand(workspaceId, sessionId);
  const [argsByToken, setArgsByToken] = useState<Record<string, string>>({});
  const [receiptByToken, setReceiptByToken] = useState<Record<string, string>>({});
  const [errorByToken, setErrorByToken] = useState<Record<string, string>>({});
  const [refused, setRefused] = useState<SessionCommandPayload | null>(null);
  const [confirming, setConfirming] = useState<SessionCommandPayload | null>(null);

  const commands = catalog?.commands ?? [];
  const sections = LANE_ORDER.map(lane => ({
    lane,
    rows: commands.filter(command => command.lane === lane),
  })).filter(section => section.rows.length > 0);

  const run = (command: SessionCommandPayload, allowUnadvertised = false) => {
    const token = command.canonical_token;
    setErrorByToken(previous => ({ ...previous, [token]: "" }));
    invoke.mutate(
      {
        name: command.canonical_token.replace(/^\//u, ""),
        request: {
          args: argsByToken[token] ?? "",
          expected_catalog_revision: catalog?.revision,
          ...(allowUnadvertised ? { allow_unadvertised: true } : {}),
        },
      },
      {
        onSuccess: receipt => {
          setConfirming(null);
          setRefused(null);
          setReceiptByToken(previous => ({
            ...previous,
            [token]: receiptLabel(receipt.advertised, receipt.turn_id),
          }));
        },
        onError: error => {
          setErrorByToken(previous => ({ ...previous, [token]: error.message }));
          // Only an explicit "not advertised" refusal has an opt-in retry; a
          // lane, availability, busy, or rewrite refusal stays final.
          setRefused(
            error instanceof SessionApiError && error.code === "command_not_advertised"
              ? command
              : null
          );
          setConfirming(null);
        },
      }
    );
  };

  if (loading && commands.length === 0) {
    return <p className="text-small-body text-subtle">Loading commands…</p>;
  }
  if (sections.length === 0) {
    return (
      <SessionInspectorEmpty
        data-testid="session-inspector-commands-empty"
        description="This agent has not announced commands. Built-in and skill commands stay in the composer."
        title="No commands"
      />
    );
  }

  return (
    <div className="flex flex-col gap-3" data-testid="session-inspector-commands">
      {sections.map(section => (
        <div className="flex flex-col gap-1.5" key={section.lane}>
          <span className="text-mono-id uppercase tracking-wide text-faint">
            {LANE_LABEL[section.lane] ?? section.lane}
          </span>
          <ul className="flex flex-col gap-1.5">
            {section.rows.map(command => (
              <CommandRow
                args={argsByToken[command.canonical_token] ?? ""}
                command={command}
                error={errorByToken[command.canonical_token] || undefined}
                key={command.id}
                onArgsChange={value =>
                  setArgsByToken(previous => ({ ...previous, [command.canonical_token]: value }))
                }
                onRun={() => run(command)}
                onSendAnyway={() => setConfirming(command)}
                pending={
                  invoke.isPending &&
                  invoke.variables?.name === command.canonical_token.replace(/^\//u, "")
                }
                receipt={receiptByToken[command.canonical_token]}
                runnable={runnable}
                unadvertised={refused?.id === command.id}
              />
            ))}
          </ul>
        </div>
      ))}
      <span className="font-mono text-mono-id text-faint">
        Catalog revision {catalog?.revision.slice(0, 12)}
      </span>
      <Dialog
        open={confirming !== null}
        onOpenChange={open => {
          if (!open) setConfirming(null);
        }}
      >
        <DialogContent data-testid="session-command-unadvertised-dialog">
          <DialogHeader>
            <DialogTitle>Send {confirming?.canonical_token} anyway?</DialogTitle>
            <DialogDescription>
              This agent did not announce the command and may not support it. It is sent as literal
              text; the agent may ignore it or answer with an error.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <DialogClose render={<Button size="sm" type="button" variant="quiet" />}>
              Cancel
            </DialogClose>
            <Button
              data-testid="session-command-unadvertised-confirm"
              onClick={() => {
                const target = confirming;
                setConfirming(null);
                if (target) run(target, true);
              }}
              size="sm"
              type="button"
              variant="secondary"
            >
              Send anyway
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}

/** Lists the daemon command projection with lane, availability, and a typed receipt. */
export function SessionInspectorCommandsSection({
  session,
  catalog,
  loading = false,
}: {
  session: SessionPayload;
  catalog?: SessionCommandsResponse;
  loading?: boolean;
}) {
  const workspaceId = session.workspace_id?.trim();
  if (!workspaceId) return null;
  const runnable = session.state === "active" && !hasActivePrompt(session);
  return (
    <SessionInspectorSection data-testid="session-inspector-commands-section">
      <SessionInspectorSectionHead>Commands</SessionInspectorSectionHead>
      <SessionInspectorCommandsControl
        catalog={catalog}
        key={`${session.id}:${workspaceId}`}
        loading={loading}
        runnable={runnable}
        sessionId={session.id}
        workspaceId={workspaceId}
      />
    </SessionInspectorSection>
  );
}
