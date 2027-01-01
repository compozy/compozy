import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { AlertTriangle } from "@compozy/ui/icons";

import { Button, Empty } from "@compozy/ui";

import { useFirstRun, type FirstRunScreen } from "../../hooks/use-first-run";
import { useFirstRunFocus } from "../../hooks/use-first-run-focus";
import type { FirstRunTarget } from "../../hooks/use-first-run-target";
import { HomeStartActions } from "../home-start-actions";
import { FirstRunGoals } from "./first-run-goals";
import { FirstRunLoading } from "./first-run-loading";
import { FirstTaskOutput } from "./first-task-output";
import { FirstTaskPreview } from "./first-task-preview";

function screenKey(screen: FirstRunScreen): string | null {
  switch (screen.kind) {
    case "preview":
      return `preview:${screen.preview.option.id}:${screen.preview.ended?.id ?? ""}`;
    case "output":
      return `output:${screen.run.id}:${screen.run.state}`;
    case "goals":
      return "goals";
    default:
      return null;
  }
}

/** The first run of one project, from the question to the result. Mount one for each project. */
export function FirstRunJourney({
  onAddProject,
  target,
}: {
  onAddProject?: () => void;
  target: FirstRunTarget;
}) {
  const { actions, cancelError, canceling, screen } = useFirstRun(target.scope);
  const headingRef = useFirstRunFocus(screenKey(screen));

  switch (screen.kind) {
    case "loading":
      return <FirstRunLoading />;
    case "error":
      return <FirstRunError closeTask={actions.closeTask} screen={screen} />;
    case "goals":
      return (
        <FirstRunGoals
          goal={screen.goal}
          goals={screen.goals}
          headingRef={headingRef}
          onAddProject={onAddProject}
          onGoal={actions.chooseGoal}
          onSkip={actions.skip}
          onTask={actions.openTask}
        />
      );
    case "preview":
      return (
        <FirstTaskPreview
          actions={actions}
          headingRef={headingRef}
          preview={screen.preview}
          projectName={target.projectName}
        />
      );
    case "output":
      return (
        <FirstTaskOutput
          actions={actions}
          cancelError={cancelError}
          canceling={canceling}
          headingRef={headingRef}
          scope={target.scope}
          screen={screen}
        />
      );
  }
}

/** The person can always retry or continue with the present start buttons. */
function FirstRunError({
  closeTask,
  screen,
}: {
  closeTask: () => void;
  screen: Extract<FirstRunScreen, { kind: "error" }>;
}) {
  const locale = useLocale();
  const ofRun = screen.of === "run";
  return (
    <div className="flex flex-col items-center gap-3">
      <Empty
        action={
          <>
            <Button onClick={screen.retry} size="sm" type="button" variant="secondary">
              {m.dashboard_retry({}, { locale })}
            </Button>
            {ofRun ? (
              <Button onClick={closeTask} size="sm" type="button" variant="ghost">
                {m.dashboard_first_all_tasks({}, { locale })}
              </Button>
            ) : null}
          </>
        }
        description={screen.message}
        fill={false}
        icon={AlertTriangle}
        role="alert"
        title={
          ofRun
            ? m.dashboard_first_failed_to_load_run({}, { locale })
            : m.dashboard_first_failed_to_load_tasks({}, { locale })
        }
      />
      {ofRun ? null : <HomeStartActions />}
    </div>
  );
}
