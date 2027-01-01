import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { TriangleAlert } from "@compozy/ui/icons";

import { Button, StateGlyph } from "@compozy/ui";

import type { AddProjectState } from "../lib/computer-projects";

export interface AddProjectActionProps {
  state: AddProjectState;
  /** The computer or the project of the row. It completes the accessible name of the button. */
  subject: string;
  onAdd: () => void;
}

/** The control at the end of a row: the action, its progress, or a new attempt after a failure. */
export function AddProjectAction({ state, subject, onAdd }: AddProjectActionProps) {
  const locale = useLocale();

  if (state.status === "adding") {
    return (
      <span
        className="inline-flex shrink-0 items-center gap-1.5 text-eyebrow text-muted-foreground"
        role="status"
      >
        <StateGlyph size="sm" state="running" />
        {m.computers_adding_project({}, { locale })}{" "}
        <span className="sr-only">· {subject}</span>
      </span>
    );
  }
  return (
    <Button className="shrink-0" onClick={onAdd} size="xs" type="button" variant="outline">
      {state.status === "failed"
        ? m.computers_try_again({}, { locale })
        : m.computers_add_project({}, { locale })}{" "}
      <span className="sr-only">· {subject}</span>
    </Button>
  );
}

/** Why the project was not added. It shows below the row. */
export function AddProjectError({ state }: { state: AddProjectState }) {
  if (state.status !== "failed") return null;
  return (
    <p className="flex items-start gap-1.5 text-eyebrow text-fg" role="alert">
      <TriangleAlert aria-hidden="true" className="mt-px size-3.5 shrink-0 text-warning" />
      <span className="min-w-0 wrap-anywhere whitespace-pre-line">{state.message}</span>
    </p>
  );
}
