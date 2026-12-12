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

import { useInspectorCommandInvocation } from "../hooks/use-inspector-command-invocation";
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

function CommandRowDetails({
  command,
  args,
  canRun,
  pending,
  onArgsChange,
}: {
  command: SessionCommandPayload;
  args: string;
  canRun: boolean;
  pending: boolean;
  onArgsChange: (value: string) => void;
}) {
  return (
    <>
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
      {command.available ? null : (
        <p className="text-small-body text-subtle">
          {command.unavailable_reason?.trim() || "Not available right now."}
        </p>
      )}
    </>
  );
}

function CommandRowActions({
  canRun,
  pending,
  receipt,
  unadvertised,
  onRun,
  onSendAnyway,
}: {
  canRun: boolean;
  pending: boolean;
  receipt?: string;
  unadvertised: boolean;
  onRun: () => void;
  onSendAnyway: () => void;
}) {
  return (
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
          disabled={!canRun || pending}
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
  );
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
      <CommandRowDetails
        args={args}
        canRun={canRun}
        command={command}
        onArgsChange={onArgsChange}
        pending={pending}
      />
      {isAgentCommand ? (
        <CommandRowActions
          canRun={canRun}
          onRun={onRun}
          onSendAnyway={onSendAnyway}
          pending={pending}
          receipt={receipt}
          unadvertised={unadvertised}
        />
      ) : null}
      {error ? <FieldError data-testid="session-command-error">{error}</FieldError> : null}
    </li>
  );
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
  const invocation = useInspectorCommandInvocation(workspaceId, sessionId, catalog);

  const commands = catalog?.commands ?? [];
  const sections = LANE_ORDER.map(lane => ({
    lane,
    rows: commands.filter(command => command.lane === lane),
  })).filter(section => section.rows.length > 0);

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
                args={invocation.argsByToken[command.canonical_token] ?? ""}
                command={command}
                error={invocation.errorByToken[command.canonical_token] || undefined}
                key={command.id}
                onArgsChange={value => invocation.setArgs(command, value)}
                onRun={() => invocation.run(command)}
                onSendAnyway={() => invocation.setConfirming(command)}
                pending={
                  invocation.pending &&
                  invocation.pendingName === command.canonical_token.replace(/^\//u, "")
                }
                receipt={invocation.receiptByToken[command.canonical_token]}
                runnable={runnable}
                unadvertised={invocation.refused?.id === command.id}
              />
            ))}
          </ul>
        </div>
      ))}
      <span className="font-mono text-mono-id text-faint">
        Catalog revision {catalog?.revision.slice(0, 12)}
      </span>
      <Dialog
        open={invocation.confirming !== null}
        onOpenChange={open => {
          if (!open) invocation.setConfirming(null);
        }}
      >
        <DialogContent data-testid="session-command-unadvertised-dialog">
          <DialogHeader>
            <DialogTitle>Send {invocation.confirming?.canonical_token} anyway?</DialogTitle>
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
                const target = invocation.confirming;
                invocation.setConfirming(null);
                if (target) invocation.run(target, true);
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
