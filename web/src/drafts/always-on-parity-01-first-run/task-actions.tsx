/** The foot of a task: the actions of its phase, and one line about them. */
import { Play } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button } from "@compozy/ui";

import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { FIRST_RUN_COPY } from "./copy";
import { isReadOnly, type TaskPhase, type TaskProvider } from "./task-model";

interface TaskActionsProps {
  phase: TaskPhase;
  provider: TaskProvider;
  ready: boolean;
  onProvider: (provider: TaskProvider) => void;
  onPhase: (phase: TaskPhase) => void;
  onBack: () => void;
}

export function TaskActions(props: TaskActionsProps) {
  return (
    <div className="shrink-0 border-t border-line-soft">
      <div className="mx-auto flex w-full max-w-3xl flex-wrap items-center justify-end gap-2 px-4 py-3 sm:px-6">
        <PhaseActions {...props} />
      </div>
    </div>
  );
}

function PhaseActions({ phase, provider, ready, onProvider, onPhase, onBack }: TaskActionsProps) {
  switch (phase) {
    case "preview":
      return (
        <PreviewActions
          onProvider={onProvider}
          onRun={() => onPhase("running")}
          provider={provider}
          ready={ready}
        />
      );
    case "running":
      return <RunningActions onCancel={() => onPhase("preview")} />;
    case "result":
      return <ResultActions onBack={onBack} />;
    default:
      return <RetryActions onRun={() => onPhase("running")} ready={ready} />;
  }
}

function PreviewActions({
  provider,
  ready,
  onProvider,
  onRun,
}: {
  provider: TaskProvider;
  ready: boolean;
  onProvider: (provider: TaskProvider) => void;
  onRun: () => void;
}) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  return (
    <>
      <ActionNote>{t.cost}</ActionNote>
      {isReadOnly(provider) ? null : (
        <Button onClick={() => onProvider("claude")} type="button" variant="secondary">
          {t.useClaude}
        </Button>
      )}
      <Button disabled={!ready} onClick={onRun} type="button" variant="primary">
        <Play aria-hidden="true" />
        {t.run}
      </Button>
    </>
  );
}

function RunningActions({ onCancel }: { onCancel: () => void }) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  return (
    <>
      <ActionNote>{t.runningHint}</ActionNote>
      <Button onClick={onCancel} type="button" variant="secondary">
        {t.cancel}
      </Button>
    </>
  );
}

function ResultActions({ onBack }: { onBack: () => void }) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  return (
    <>
      <ActionNote>{t.finished}</ActionNote>
      <Button onClick={onBack} type="button" variant="ghost">
        {t.another}
      </Button>
      <Button type="button" variant="secondary">
        {t.routine}
      </Button>
      <Button type="button" variant="primary">
        {t.session}
      </Button>
    </>
  );
}

function RetryActions({ ready, onRun }: { ready: boolean; onRun: () => void }) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  return (
    <>
      <ActionNote>{t.cost}</ActionNote>
      <Button disabled={!ready} onClick={onRun} type="button" variant="primary">
        {t.again}
      </Button>
    </>
  );
}

function ActionNote({ children }: { children: ReactNode }) {
  return (
    <p className="min-w-0 basis-full text-small-body text-pretty text-muted-foreground sm:me-auto sm:basis-0 sm:grow">
      {children}
    </p>
  );
}
