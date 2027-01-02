/** The parts of a move outside the window of its session. Each chunk loads when its part shows. */
import * as m from "@compozy/i18n/messages/agent_moves";
import { useLocale } from "@compozy/i18n/react";
import { Component, lazy, Suspense, type ReactNode } from "react";

import { Button, ConfirmDialog } from "@compozy/ui";

import type { AgentPausedDialogProps } from "./agent-paused-dialog";
import type { HeldAgentProps } from "./held-agent";

const HeldRow = lazy(() =>
  import("./held-agent").then(module => ({ default: module.HeldAgentRow }))
);
const HeldDialog = lazy(() =>
  import("./held-agent").then(module => ({ default: module.HeldAgentDialog }))
);
const PausedDialog = lazy(() =>
  import("./agent-paused-dialog").then(module => ({ default: module.AgentPausedDialog }))
);

interface LoadBoundaryProps {
  fallback: ReactNode;
  children: ReactNode;
}

class LoadBoundary extends Component<LoadBoundaryProps, { failed: boolean }> {
  state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  render(): ReactNode {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}

/** The browser keeps a failed chunk, so only a reload of the window asks for it again. */
function reload() {
  window.location.reload();
}

function RowNotLoaded() {
  const locale = useLocale();
  return (
    <>
      <span className="min-w-0 flex-1 text-small-body text-muted-foreground" role="alert">
        {m.agent_moves_not_loaded({}, { locale })}
      </span>
      <Button onClick={reload} size="xs" type="button" variant="secondary">
        {m.agent_moves_reload({}, { locale })}
      </Button>
    </>
  );
}

function DialogNotLoaded({ onClose }: { onClose: () => void }) {
  const locale = useLocale();
  return (
    <ConfirmDialog
      cancelLabel={m.agent_moves_close({}, { locale })}
      confirmLabel={m.agent_moves_reload({}, { locale })}
      description={m.agent_moves_not_loaded_body({}, { locale })}
      onConfirm={reload}
      onOpenChange={open => !open && onClose()}
      open
      title={m.agent_moves_not_loaded({}, { locale })}
    />
  );
}

/** `fallback` names the agent until its move arrives. */
export function LazyHeldAgentRow({
  fallback,
  ...props
}: HeldAgentProps & { readOnly: boolean; fallback: ReactNode }) {
  return (
    <LoadBoundary fallback={<RowNotLoaded />}>
      <Suspense fallback={fallback}>
        <HeldRow {...props} />
      </Suspense>
    </LoadBoundary>
  );
}

export function LazyHeldAgentDialog(props: HeldAgentProps & { onClose: () => void }) {
  return (
    <LoadBoundary fallback={<DialogNotLoaded onClose={props.onClose} />}>
      <Suspense fallback={null}>
        <HeldDialog {...props} />
      </Suspense>
    </LoadBoundary>
  );
}

export function LazyAgentPausedDialog(props: AgentPausedDialogProps) {
  return (
    <LoadBoundary fallback={<DialogNotLoaded onClose={props.onClose} />}>
      <Suspense fallback={null}>
        <PausedDialog {...props} />
      </Suspense>
    </LoadBoundary>
  );
}
