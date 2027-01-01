/** One task, from the preview to its result. The screen stays; only its body and its actions change. */
import {
  ArrowLeft,
  ClipboardPaste,
  FolderTree,
  Play,
  RefreshCw,
  RotateCcw,
  TriangleAlert,
} from "@compozy/ui/icons";
import { ClaudeLogo, GeminiLogo } from "@compozy/ui/logos";
import { useEffect, useId, useState, type ReactNode } from "react";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Markdown,
  MetaLine,
  MetadataList,
  Pill,
  Skeleton,
  Spinner,
  Textarea,
} from "@compozy/ui";

import { useDraftCopy } from "../always-on-parity-shared/locale";
import { FIRST_RUN_COPY, NEW_READ, READS, type FirstTask } from "./copy";

export type TaskPhase = "preview" | "running" | "result" | "failed" | "interrupted";
export type TaskProvider = "claude" | "gemini";

const PROVIDER = {
  claude: { name: "Claude", model: "Opus 5.6", Logo: ClaudeLogo },
  gemini: { name: "Gemini", model: "3.5 Pro", Logo: GeminiLogo },
} as const;

/** The run on screen started twelve seconds ago. */
const STARTED_AT = 12;

export function FirstRunTask({
  task,
  phase,
  provider,
  signedOut,
  previewChanged,
  text,
  onText,
  onSignIn,
  onProvider,
  onPhase,
  onBack,
}: {
  task: FirstTask;
  phase: TaskPhase;
  provider: TaskProvider;
  /** From the status of the provider, never from a failed run. */
  signedOut: boolean;
  /** The start was refused because the files or the model are not the ones of the preview. */
  previewChanged: boolean;
  text: string;
  onText: (text: string) => void;
  onSignIn: () => void;
  onProvider: (provider: TaskProvider) => void;
  onPhase: (phase: TaskPhase) => void;
  onBack: () => void;
}) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  const readOnly = provider === "claude";
  const { name, model } = PROVIDER[provider];
  /** Every moment without a run or a result shows what the next run reads. */
  const editable = phase !== "running" && phase !== "result";
  const ready = readOnly && !signedOut && (task.reads === "project" || text.trim() !== "");

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto flex w-full max-w-3xl flex-col gap-5 px-4 py-6 sm:px-6">
          <header className="flex flex-col items-start gap-1">
            {phase === "running" ? null : (
              <Button
                className="-ms-2 mb-1.5"
                onClick={onBack}
                size="sm"
                type="button"
                variant="ghost"
              >
                <ArrowLeft aria-hidden="true" />
                {t.back}
              </Button>
            )}
            <h1 className="text-display-2xl font-semibold text-balance text-fg-strong">
              {task.title}
            </h1>
            {editable ? (
              <p className="text-small-body text-pretty text-muted-foreground">{task.line}</p>
            ) : (
              <MetaLine className="text-small-body text-muted-foreground">
                <MetaLine.Item>{`${name} · ${model}`}</MetaLine.Item>
                <MetaLine.Item>
                  {task.reads === "project" ? t.readsProject : t.readsText}
                </MetaLine.Item>
              </MetaLine>
            )}
          </header>

          {phase === "failed" || phase === "interrupted" ? (
            <Alert variant={phase === "failed" ? "warning" : "neutral"}>
              {phase === "failed" ? (
                <TriangleAlert aria-hidden="true" className="size-4" />
              ) : (
                <RotateCcw aria-hidden="true" className="size-4" />
              )}
              <AlertTitle>{phase === "failed" ? t.failedTitle : t.interruptedTitle}</AlertTitle>
              <AlertDescription>
                {phase === "failed" ? t.failedBody : t.interruptedBody}
              </AlertDescription>
            </Alert>
          ) : null}
          {phase === "preview" && previewChanged ? (
            <Alert variant="neutral">
              <RefreshCw aria-hidden="true" className="size-4" />
              <AlertTitle>{t.changedTitle}</AlertTitle>
              <AlertDescription>{t.changedBody}</AlertDescription>
            </Alert>
          ) : null}
          {phase === "preview" && signedOut ? (
            <Alert variant="warning">
              <TriangleAlert aria-hidden="true" className="size-4" />
              <AlertTitle>{t.signedOutTitle}</AlertTitle>
              <AlertDescription>{t.signedOutBody}</AlertDescription>
              <AlertActions>
                <Button onClick={onSignIn} size="xs" type="button" variant="secondary">
                  {t.signIn}
                </Button>
              </AlertActions>
            </Alert>
          ) : null}
          {editable ? (
            <>
              <TaskScope changed={previewChanged} provider={provider} task={task} />
              {task.reads === "text" ? <PastedText onText={onText} text={text} /> : null}
              {readOnly ? null : (
                <Alert variant="warning">
                  <TriangleAlert aria-hidden="true" className="size-4" />
                  <AlertDescription className="text-fg-2">{t.noReadOnly}</AlertDescription>
                </Alert>
              )}
            </>
          ) : null}
          {phase === "running" ? <RunningBody project={task.reads === "project"} /> : null}
          {phase === "result" ? (
            <Markdown className="rounded-lg bg-card px-5 py-4.5 shadow-card">{t.result}</Markdown>
          ) : null}
        </div>
      </div>

      <ActionBar>
        {phase === "preview" ? (
          <>
            <ActionNote>{t.cost}</ActionNote>
            {readOnly ? null : (
              <Button onClick={() => onProvider("claude")} type="button" variant="secondary">
                {t.useClaude}
              </Button>
            )}
            <Button
              disabled={!ready}
              onClick={() => onPhase("running")}
              type="button"
              variant="primary"
            >
              <Play aria-hidden="true" />
              {t.run}
            </Button>
          </>
        ) : null}
        {phase === "running" ? (
          <>
            <ActionNote>{t.runningHint}</ActionNote>
            <Button onClick={() => onPhase("preview")} type="button" variant="secondary">
              {t.cancel}
            </Button>
          </>
        ) : null}
        {phase === "result" ? (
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
        ) : null}
        {phase === "failed" || phase === "interrupted" ? (
          <>
            <ActionNote>{t.cost}</ActionNote>
            <Button
              disabled={!ready}
              onClick={() => onPhase("running")}
              type="button"
              variant="primary"
            >
              {t.again}
            </Button>
          </>
        ) : null}
      </ActionBar>
    </div>
  );
}

function ActionBar({ children }: { children: ReactNode }) {
  return (
    <div className="shrink-0 border-t border-line-soft">
      <div className="mx-auto flex w-full max-w-3xl flex-wrap items-center justify-end gap-2 px-4 py-3 sm:px-6">
        {children}
      </div>
    </div>
  );
}

function ActionNote({ children }: { children: ReactNode }) {
  return (
    <p className="min-w-0 basis-full text-small-body text-pretty text-muted-foreground sm:me-auto sm:basis-0 sm:grow">
      {children}
    </p>
  );
}

function TaskScope({
  provider,
  task,
  changed,
}: {
  provider: TaskProvider;
  task: FirstTask;
  changed: boolean;
}) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  const { name, model, Logo } = PROVIDER[provider];
  const Source = task.reads === "project" ? FolderTree : ClipboardPaste;
  const rows: { label: string; icon: ReactNode; value: ReactNode }[] = [
    {
      label: t.rowReads,
      icon: <Source aria-hidden="true" className="size-4 text-muted-foreground" />,
      value: task.reads === "project" ? <ProjectReads changed={changed} /> : t.scopeText,
    },
    {
      label: t.rowProvider,
      icon: <Logo aria-hidden="true" className="size-4" />,
      value: `${name} · ${model}`,
    },
    { label: t.rowLimit, icon: null, value: t.limit },
  ];
  return (
    <MetadataList className="gap-y-0 rounded-lg bg-card shadow-card">
      {rows.map(row => (
        <MetadataList.Row
          className="items-start border-b border-line-soft px-4 py-3 last:border-b-0"
          key={row.label}
          label={row.label}
          termProps={{ className: "leading-5" }}
          valueProps={{ className: "flex items-start gap-2 text-fg" }}
        >
          {row.icon ? <span className="flex h-5 shrink-0 items-center">{row.icon}</span> : null}
          <div className="min-w-0 flex-1 leading-5 text-pretty">{row.value}</div>
        </MetadataList.Row>
      ))}
    </MetadataList>
  );
}

/** What the run reads, exactly: the count, and the paths one click away. */
function ProjectReads({ changed }: { changed: boolean }) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  const [open, setOpen] = useState(changed);
  return (
    <Collapsible onOpenChange={setOpen} open={open}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span>{t.scopeProject}</span>
        <CollapsibleTrigger
          render={<Button className="-my-1 -ms-2" size="xs" type="button" variant="ghost" />}
        >
          {open ? t.hideFiles : t.showFiles}
        </CollapsibleTrigger>
      </div>
      <CollapsibleContent>
        <ul className="flex flex-col gap-1 pt-2.5">
          {READS.map(path => (
            <li
              className="flex items-start gap-2 font-mono text-mono-id text-muted-foreground"
              key={path}
            >
              <span className="min-w-0 wrap-anywhere">{path}</span>
              {changed && path === NEW_READ ? (
                <Pill size="sm" tone="neutral">
                  {t.newFile}
                </Pill>
              ) : null}
            </li>
          ))}
        </ul>
      </CollapsibleContent>
    </Collapsible>
  );
}

function PastedText({ text, onText }: { text: string; onText: (text: string) => void }) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  const id = useId();
  return (
    <div className="flex flex-col gap-2">
      <label className="text-small-body font-medium text-fg" htmlFor={id}>
        {t.pasteLabel}
      </label>
      <Textarea
        aria-describedby={`${id}-count`}
        className="min-h-32"
        id={id}
        maxLength={20000}
        onChange={event => onText(event.target.value)}
        placeholder={t.paste}
        value={text}
      />
      <p className="text-meta text-subtle tabular-nums" id={`${id}-count`}>
        {t.count(String(text.length))}
      </p>
    </div>
  );
}

function RunningBody({ project }: { project: boolean }) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  const [seconds, setSeconds] = useState(STARTED_AT);
  useEffect(() => {
    const timer = window.setInterval(() => setSeconds(value => value + 1), 1000);
    return () => window.clearInterval(timer);
  }, []);
  return (
    <section className="overflow-hidden rounded-lg bg-card shadow-card">
      <div
        className="flex items-center gap-2.5 border-b border-line-soft px-5 py-3.5"
        role="status"
      >
        <Spinner className="size-4" />
        <span className="min-w-0 flex-1 text-small-body text-fg">
          {project ? t.running : t.runningText}
        </span>
        <span aria-hidden="true" className="text-small-body text-subtle tabular-nums">
          {`${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`}
        </span>
      </div>
      <div aria-hidden="true" className="flex flex-col gap-3.5 px-5 py-5">
        {[88, 96, 54, 0, 30, 91, 84, 62].map((width, line) =>
          width === 0 ? (
            <span className="h-1" key={line} />
          ) : (
            <Skeleton className="h-4" key={line} style={{ width: `${width}%` }} />
          )
        )}
      </div>
    </section>
  );
}
