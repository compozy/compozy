import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  buttonVariants,
} from "@compozy/ui";

import { deferComponent } from "@/lib/defer-component";

import { useFirstTaskNext } from "../../hooks/use-first-task-next";
import type { FirstTaskRun, FirstTaskScope } from "../../types";
import { FirstRunActionBar } from "./first-run-parts";

const FirstTaskRoutineEditor = deferComponent(() =>
  import("./first-task-routine-editor").then(module => module.FirstTaskRoutineEditor)
);

/** What comes after a result: another task, a routine, or a session. */
export function FirstTaskNext({
  onAnother,
  run,
  scope,
  title,
}: {
  onAnother: () => void;
  run: FirstTaskRun;
  scope: FirstTaskScope;
  title: string;
}) {
  const locale = useLocale();
  const next = useFirstTaskNext(scope, run, title);
  return (
    <>
      {next.routineError ? (
        <Alert variant="warning">
          <AlertTitle>{m.dashboard_first_failed_to_suggest_routine({}, { locale })}</AlertTitle>
          <AlertDescription>{next.routineError}</AlertDescription>
        </Alert>
      ) : null}
      {next.routineSettled ? <SettledRoutine status={next.routineSettled} /> : null}
      <FirstRunActionBar note={m.dashboard_first_finished({}, { locale })}>
        <Button onClick={onAnother} type="button" variant="ghost">
          {m.dashboard_first_another({}, { locale })}
        </Button>
        <Button
          disabled={next.routinePending}
          onClick={next.makeRoutine}
          type="button"
          variant="secondary"
        >
          {m.dashboard_first_routine({}, { locale })}
        </Button>
        <Button onClick={next.continueInSession} type="button" variant="primary">
          {m.dashboard_first_session({}, { locale })}
        </Button>
      </FirstRunActionBar>
      {next.review ? (
        <FirstTaskRoutineEditor
          key={next.review.request}
          onSaved={next.complete}
          suggestion={next.review.suggestion}
        />
      ) : null}
    </>
  );
}

/** The person already answered this suggestion, so the daemon does not open it again. */
function SettledRoutine({ status }: { status: string }) {
  const locale = useLocale();
  return (
    <Alert role="status" variant="neutral">
      <AlertDescription className="text-fg">
        {status === "accepted"
          ? m.dashboard_first_routine_accepted({}, { locale })
          : m.dashboard_first_routine_dismissed({}, { locale })}
      </AlertDescription>
      <AlertActions>
        <Link className={buttonVariants({ size: "xs", variant: "secondary" })} to="/automations">
          {m.dashboard_first_open_automations({}, { locale })}
        </Link>
      </AlertActions>
    </Alert>
  );
}
