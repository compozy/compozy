import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";

import { Button, Skeleton } from "@compozy/ui";

import {
  useComputerProjects,
  type ComputerProjectsController,
} from "../hooks/use-computer-projects";
import {
  addedProjectText,
  missingItemTexts,
  type ComputerProjectView,
} from "../lib/computer-projects";
import type { ComputerFixture } from "../lib/remote-computers-types";
import { AddProjectAction, AddProjectError } from "./add-project-action";

/** The **Projects** group of the computer details, with the data of the daemon. */
export function ComputerProjects({ computer }: { computer: ComputerFixture }) {
  const projects = useComputerProjects(computer);
  return (
    <ComputerProjectsView
      {...projects}
      computerName={computer.name}
      manualOnly={computer.loadBalancingWeight === 0}
    />
  );
}

export interface ComputerProjectsViewProps extends ComputerProjectsController {
  computerName: string;
  /** True when Auto does not use the computer. */
  manualOnly: boolean;
}

/** The projects of this computer that the other one does not have, each with **Add project**. */
export function ComputerProjectsView({
  available,
  computerName,
  error,
  isLoading,
  manualOnly,
  onAdd,
  onRetryRead,
  projects,
}: ComputerProjectsViewProps) {
  const locale = useLocale();
  if (!available) return null;

  return (
    <section
      className="flex flex-col gap-3 border-t border-line-soft pt-4"
      data-testid="computer-details-projects"
    >
      <h3 className="text-small-body font-semibold text-fg-strong">
        {m.computers_projects_title({}, { locale })}
      </h3>
      {isLoading ? <Skeleton className="h-6 w-full" /> : null}
      {error ? (
        <div className="flex items-start justify-between gap-3">
          <p className="min-w-0 text-meta wrap-anywhere text-muted-foreground" role="alert">
            {error}
          </p>
          <Button
            className="shrink-0"
            onClick={onRetryRead}
            size="xs"
            type="button"
            variant="secondary"
          >
            {m.computers_try_again({}, { locale })}
          </Button>
        </div>
      ) : null}
      {!isLoading && !error && projects.length === 0 ? (
        <p className="text-meta text-muted-foreground">
          {m.computers_projects_all_present({ computer: computerName }, { locale })}
        </p>
      ) : null}
      {projects.length > 0 ? (
        <ul className="flex flex-col gap-3">
          {projects.map(project => (
            <ComputerProjectRow
              computerName={computerName}
              key={project.id}
              manualOnly={manualOnly}
              onAdd={() => onAdd(project.id)}
              project={project}
            />
          ))}
        </ul>
      ) : null}
    </section>
  );
}

function ComputerProjectRow({
  computerName,
  manualOnly,
  onAdd,
  project,
}: {
  computerName: string;
  manualOnly: boolean;
  onAdd: () => void;
  project: ComputerProjectView;
}) {
  const locale = useLocale();
  const { hasOrigin, name, state } = project;

  return (
    <li className="flex flex-col gap-1" data-testid={`computer-project-${project.id}`}>
      <div className="flex min-h-6 items-center justify-between gap-3">
        <span className="min-w-0 text-form-input font-medium wrap-anywhere text-fg">{name}</span>
        {state.status === "added" ? null : hasOrigin ? (
          <AddProjectAction onAdd={onAdd} state={state} subject={name} />
        ) : (
          <span className="shrink-0 text-eyebrow text-muted-foreground">
            {m.computers_project_no_origin({}, { locale })}
          </span>
        )}
      </div>
      <AddProjectError state={state} />
      {state.status === "added" ? (
        <div
          className="flex flex-col gap-0.5 text-meta wrap-anywhere text-muted-foreground"
          role="status"
        >
          <p>{addedProjectText(state.project, computerName, locale)}</p>
          {missingItemTexts(state.project, computerName, locale).map(text => (
            <p className="text-fg" key={text}>
              {text}
            </p>
          ))}
          {manualOnly ? <p>{m.computers_project_manual_only({}, { locale })}</p> : null}
        </div>
      ) : null}
    </li>
  );
}
