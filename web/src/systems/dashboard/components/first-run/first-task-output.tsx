import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import type { Ref } from "react";

import {
  Alert,
  AlertDescription,
  Button,
  Markdown,
  MetaLine,
  Skeleton,
  Spinner,
} from "@compozy/ui";

import { useSecondClock } from "@/hooks/use-second-clock";

import type { FirstRunActions, FirstRunScreen } from "../../hooks/use-first-run";
import type { FirstTaskScope } from "../../types";
import { FirstRunActionBar, FirstRunBackButton, FirstRunHeading } from "./first-run-parts";
import { FirstTaskNext } from "./first-task-next";

type OutputScreen = Extract<FirstRunScreen, { kind: "output" }>;

/** A run in progress, or its result, on the screen where the person confirmed it. */
export function FirstTaskOutput({
  actions,
  canceling,
  cancelError,
  headingRef,
  scope,
  screen,
}: {
  actions: FirstRunActions;
  canceling: boolean;
  cancelError: string | null;
  headingRef?: Ref<HTMLHeadingElement>;
  scope: FirstTaskScope;
  screen: OutputScreen;
}) {
  const locale = useLocale();
  const { option, provider, ref: runRef, run } = screen;
  const title = option?.title ?? runRef.title ?? m.dashboard_first_untitled({}, { locale });
  const readsFiles = run.reads.length > 0;
  const running = run.state === "running";
  return (
    <div className="flex flex-col gap-5" data-testid="home-first-task-output">
      <header className="flex flex-col items-start gap-1">
        {running ? null : <FirstRunBackButton onBack={actions.closeTask} />}
        <FirstRunHeading ref={headingRef}>{title}</FirstRunHeading>
        <MetaLine className="text-small-body text-muted-foreground">
          <MetaLine.Item>{`${provider.name} · ${provider.model}`}</MetaLine.Item>
          <MetaLine.Item>
            {readsFiles
              ? m.dashboard_first_reads_project({}, { locale })
              : m.dashboard_first_reads_text({}, { locale })}
          </MetaLine.Item>
        </MetaLine>
      </header>
      {running ? (
        <>
          <RunningBody readsFiles={readsFiles} startedAt={runRef.startedAt} />
          {cancelError ? (
            <Alert variant="warning">
              <AlertDescription>{cancelError}</AlertDescription>
            </Alert>
          ) : null}
          <FirstRunActionBar note={m.dashboard_first_running_hint({}, { locale })}>
            <Button
              disabled={canceling}
              onClick={() => actions.cancel(run.id)}
              type="button"
              variant="secondary"
            >
              {canceling
                ? m.dashboard_first_canceling({}, { locale })
                : m.dashboard_first_cancel({}, { locale })}
            </Button>
          </FirstRunActionBar>
        </>
      ) : (
        <>
          <Markdown className="rounded-lg bg-card px-5 py-4.5 shadow-card">
            {run.result ?? ""}
          </Markdown>
          <FirstTaskNext onAnother={actions.closeTask} run={run} scope={scope} title={title} />
        </>
      )}
    </div>
  );
}

const LINES = [
  ["title", "w-11/12"],
  ["first", "w-full"],
  ["second", "w-1/2"],
  ["third", "w-10/12"],
  ["fourth", "w-2/3"],
] as const;

function RunningBody({ readsFiles, startedAt }: { readsFiles: boolean; startedAt?: number }) {
  const locale = useLocale();
  return (
    <section className="overflow-hidden rounded-lg bg-card shadow-card">
      <div className="flex items-center gap-2.5 border-b border-line-soft px-5 py-3.5">
        <span className="flex min-w-0 flex-1 items-center gap-2.5" role="status">
          <Spinner aria-hidden="true" className="size-4" />
          <span className="min-w-0 text-small-body text-fg">
            {readsFiles
              ? m.dashboard_first_reading_files({}, { locale })
              : m.dashboard_first_reading_text({}, { locale })}
          </span>
        </span>
        {startedAt === undefined ? null : <Elapsed startedAt={startedAt} />}
      </div>
      <div aria-hidden="true" className="flex flex-col gap-3.5 px-5 py-5">
        {LINES.map(([id, width]) => (
          <Skeleton className={`h-4 ${width}`} key={id} />
        ))}
      </div>
    </section>
  );
}

/** Outside the live region, so a screen reader does not read each second. */
function Elapsed({ startedAt }: { startedAt: number }) {
  const seconds = Math.max(0, Math.floor((useSecondClock() - startedAt) / 1000));
  return (
    <span aria-hidden="true" className="text-small-body text-subtle tabular-nums">
      {`${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`}
    </span>
  );
}
