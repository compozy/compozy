/** The parts of the chooser with a body. Their chunk loads the first time that one of them shows. */
import * as m from "@compozy/i18n/messages/agent_looks";
import { useLocale } from "@compozy/i18n/react";
import { Spinner } from "@compozy/ui";
import { Component, Suspense, lazy, type ReactNode } from "react";

import type { AgentFigureProps, BodyPartProps } from "./body-chunk";

const AgentFigure = lazy(() =>
  import("./body-chunk").then(module => ({ default: module.AgentFigure }))
);
const BodyWord = lazy(() => import("./body-chunk").then(module => ({ default: module.BodyWord })));
const BodyPart = lazy(() => import("./body-chunk").then(module => ({ default: module.BodyPart })));

interface BodyBoundaryProps {
  /** What shows when the bodies do not load. */
  fallback: ReactNode;
  children: ReactNode;
}

/** Without the bodies the head still works, and the text that a person typed around it stays. */
class BodyBoundary extends Component<BodyBoundaryProps, { failed: boolean }> {
  state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  render(): ReactNode {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}

/** `head` shows until the bodies arrive, and when they do not. */
export function LazyAgentFigure({ head, ...figure }: AgentFigureProps & { head: ReactNode }) {
  return (
    <BodyBoundary fallback={head}>
      <Suspense fallback={head}>
        <AgentFigure {...figure} />
      </Suspense>
    </BodyBoundary>
  );
}

export function LazyBodyWord(props: Pick<AgentFigureProps, "appearance" | "name">) {
  return (
    <BodyBoundary fallback={null}>
      <Suspense fallback={null}>
        <BodyWord {...props} />
      </Suspense>
    </BodyBoundary>
  );
}

function BodiesMissing() {
  const locale = useLocale();
  return (
    <p className="m-auto text-small-body text-muted-foreground" role="status">
      {m.agent_looks_chooser_bodies_missing({}, { locale })}
    </p>
  );
}

export function LazyBodyPart(props: BodyPartProps) {
  return (
    <BodyBoundary fallback={<BodiesMissing />}>
      <Suspense fallback={<Spinner className="m-auto" />}>
        <BodyPart {...props} />
      </Suspense>
    </BodyBoundary>
  );
}
