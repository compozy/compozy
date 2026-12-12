import {
  Button,
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Eyebrow,
  FieldError,
  Input,
  Spinner,
} from "@compozy/ui";

import {
  unlistedCommandRow,
  useInspectorCommandInvocation,
} from "../hooks/use-inspector-command-invocation";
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
        <Eyebrow className="ml-auto shrink-0 text-faint" variant="caps">
          {LANE_LABEL[command.lane] ?? command.lane}
        </Eyebrow>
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

/**
 * The way to reach a command the catalog does not list. The operator names it,
 * the daemon decides whether the agent announced it, and a refusal offers the
 * confirmed opt-in. The catalog revision is not sent: a name the catalog does
 * not list has no revision to check, and the daemon owns the truth.
 */
function UnlistedCommandForm({
  args,
  disabled,
  error,
  name,
  onArgsChange,
  onNameChange,
  onRun,
  onSendAnyway,
  pending,
  receipt,
  unadvertised,
}: {
  args: string;
  disabled: boolean;
  error?: string;
  name: string;
  onArgsChange: (value: string) => void;
  onNameChange: (value: string) => void;
  onRun: () => void;
  onSendAnyway: () => void;
  pending: boolean;
  receipt?: string;
  unadvertised: boolean;
}) {
  return (
    <div className="flex flex-col gap-1.5" data-testid="session-inspector-unlisted-command">
      <Eyebrow className="text-faint" variant="caps">
        Other command
      </Eyebrow>
      <div className="flex items-center gap-2">
        <Input
          aria-label="Unlisted command name"
          disabled={disabled || pending}
          onChange={event => onNameChange(event.target.value)}
          placeholder="command name"
          value={name}
        />
        <Input
          aria-label="Unlisted command arguments"
          disabled={disabled || pending}
          onChange={event => onArgsChange(event.target.value)}
          placeholder="arguments"
          value={args}
        />
        <Button
          aria-busy={pending}
          aria-label="Send the named command"
          data-testid="session-inspector-unlisted-run"
          disabled={disabled || pending || name.trim() === ""}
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
            data-testid="session-inspector-unlisted-send-anyway"
            disabled={disabled || pending}
            onClick={onSendAnyway}
            size="sm"
            type="button"
            variant="quiet"
          >
            Send anyway…
          </Button>
        ) : null}
      </div>
      {receipt ? (
        <span
          className="text-small-body text-muted-foreground"
          data-testid="session-inspector-unlisted-receipt"
        >
          {receipt}
        </span>
      ) : null}
      {error ? (
        <FieldError data-testid="session-inspector-unlisted-error">{error}</FieldError>
      ) : null}
      <p className="text-small-body text-subtle">
        A command this agent never announced is refused first; a confirmation then offers to send it
        anyway.
      </p>
    </div>
  );
}

/** The unlisted form bound to the inspector's invocation state. */
function BoundUnlistedCommandForm({
  disabled,
  invocation,
}: {
  disabled: boolean;
  invocation: ReturnType<typeof useInspectorCommandInvocation>;
}) {
  const token = invocation.unlistedToken;
  const refused = invocation.refused;
  return (
    <UnlistedCommandForm
      args={token ? (invocation.argsByToken[token] ?? "") : ""}
      disabled={disabled}
      error={token ? invocation.errorByToken[token] : undefined}
      name={invocation.unlistedName}
      onArgsChange={value => {
        if (token) invocation.setArgs(unlistedCommandRow(token), value);
      }}
      onNameChange={invocation.setUnlistedName}
      onRun={invocation.runUnlisted}
      onSendAnyway={() => {
        if (token) invocation.setConfirming(unlistedCommandRow(token));
      }}
      pending={invocation.pendingTokens.has(token)}
      receipt={token ? invocation.receiptByToken[token] : undefined}
      unadvertised={refused !== null && refused.id === `unlisted:${token.replace(/^\//u, "")}`}
    />
  );
}

/**
 * The confirmation that sends a command the agent never announced. It opens
 * for whichever row the daemon refused as unadvertised, whether the catalog
 * listed it or the operator named it by hand.
 */
function UnadvertisedCommandDialog({
  confirming,
  onCancel,
  onConfirm,
}: {
  confirming: SessionCommandPayload | null;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  return (
    <Dialog open={confirming !== null} onOpenChange={open => !open && onCancel()}>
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
            onClick={onConfirm}
            size="sm"
            type="button"
            variant="secondary"
          >
            Send anyway
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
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

  const dialog = (
    <UnadvertisedCommandDialog
      confirming={invocation.confirming}
      onCancel={() => invocation.setConfirming(null)}
      onConfirm={() => {
        const target = invocation.confirming;
        invocation.setConfirming(null);
        if (target) invocation.run(target, true);
      }}
    />
  );

  if (loading && commands.length === 0) {
    return <p className="text-small-body text-subtle">Loading commands…</p>;
  }
  if (sections.length === 0) {
    return (
      <>
        <SessionInspectorEmpty
          data-testid="session-inspector-commands-empty"
          description="This agent has not announced commands. Built-in and skill commands stay in the composer."
          title="No commands"
        />
        <BoundUnlistedCommandForm disabled={!runnable} invocation={invocation} />
        {dialog}
      </>
    );
  }

  return (
    <div className="flex flex-col gap-3" data-testid="session-inspector-commands">
      {sections.map(section => (
        <div className="flex flex-col gap-1.5" key={section.lane}>
          <Eyebrow className="text-faint" variant="caps">
            {LANE_LABEL[section.lane] ?? section.lane}
          </Eyebrow>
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
                pending={invocation.pendingTokens.has(command.canonical_token)}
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
      <BoundUnlistedCommandForm disabled={!runnable} invocation={invocation} />
      {dialog}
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
