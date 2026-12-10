import { useState } from "react";
import { Button, FieldError, Input, Spinner } from "@compozy/ui";

import { useInvokeSessionCommand } from "../hooks/use-invoke-session-command";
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
  onArgsChange: (value: string) => void;
  onRun: () => void;
}

function CommandRow({
  command,
  args,
  pending,
  receipt,
  error,
  onArgsChange,
  onRun,
}: CommandRowProps) {
  const canRun = command.lane === "agent" && command.available;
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
      {canRun ? (
        <div className="flex items-center gap-2">
          <Button
            aria-busy={pending}
            disabled={pending}
            onClick={onRun}
            size="sm"
            type="button"
            variant="secondary"
          >
            {pending ? <Spinner aria-hidden="true" className="size-3" /> : null}
            Run
          </Button>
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
}: {
  workspaceId: string;
  sessionId: string;
  catalog?: SessionCommandsResponse;
  loading: boolean;
}) {
  const invoke = useInvokeSessionCommand(workspaceId, sessionId);
  const [argsByToken, setArgsByToken] = useState<Record<string, string>>({});
  const [receiptByToken, setReceiptByToken] = useState<Record<string, string>>({});
  const [errorByToken, setErrorByToken] = useState<Record<string, string>>({});

  const commands = catalog?.commands ?? [];
  const sections = LANE_ORDER.map(lane => ({
    lane,
    rows: commands.filter(command => command.lane === lane),
  })).filter(section => section.rows.length > 0);

  const run = (command: SessionCommandPayload) => {
    const token = command.canonical_token;
    setErrorByToken(previous => ({ ...previous, [token]: "" }));
    invoke.mutate(
      {
        name: command.canonical_token.replace(/^\//u, ""),
        request: {
          args: argsByToken[token] ?? "",
          expected_catalog_revision: catalog?.revision,
        },
      },
      {
        onSuccess: receipt => {
          setReceiptByToken(previous => ({
            ...previous,
            [token]: receiptLabel(receipt.advertised, receipt.turn_id),
          }));
        },
        onError: error => {
          setErrorByToken(previous => ({ ...previous, [token]: error.message }));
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
                pending={
                  invoke.isPending &&
                  invoke.variables?.name === command.canonical_token.replace(/^\//u, "")
                }
                receipt={receiptByToken[command.canonical_token]}
              />
            ))}
          </ul>
        </div>
      ))}
      <span className="font-mono text-mono-id text-faint">
        Catalog revision {catalog?.revision.slice(0, 12)}
      </span>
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
  return (
    <SessionInspectorSection data-testid="session-inspector-commands-section">
      <SessionInspectorSectionHead>Commands</SessionInspectorSectionHead>
      <SessionInspectorCommandsControl
        catalog={catalog}
        key={`${session.id}:${workspaceId}`}
        loading={loading}
        sessionId={session.id}
        workspaceId={workspaceId}
      />
    </SessionInspectorSection>
  );
}
