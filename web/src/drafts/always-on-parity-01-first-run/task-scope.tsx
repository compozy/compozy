/** What the next run reads, who runs it and its limit, with the field for a pasted text. */
import { ClipboardPaste, FolderTree, TriangleAlert } from "@compozy/ui/icons";
import { useId, useState, type ReactNode } from "react";

import {
  Alert,
  AlertDescription,
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  MetadataList,
  Pill,
  Textarea,
} from "@compozy/ui";

import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { FIRST_RUN_COPY, NEW_READ, READS, type FirstTask } from "./copy";
import { isReadOnly, PROVIDER, type TaskProvider } from "./task-model";

export function TaskInputs({
  task,
  provider,
  changed,
  text,
  onText,
}: {
  task: FirstTask;
  provider: TaskProvider;
  changed: boolean;
  text: string;
  onText: (text: string) => void;
}) {
  const t = useDraftCopy(FIRST_RUN_COPY);
  return (
    <>
      <TaskScope changed={changed} provider={provider} task={task} />
      {task.reads === "text" ? <PastedText onText={onText} text={text} /> : null}
      {isReadOnly(provider) ? null : (
        <Alert variant="warning">
          <TriangleAlert aria-hidden="true" className="size-4" />
          <AlertDescription className="text-fg-2">{t.noReadOnly}</AlertDescription>
        </Alert>
      )}
    </>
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
  /** A changed list starts open, until the person closes it. */
  const [toggled, setToggled] = useState<boolean | null>(null);
  const open = toggled ?? changed;
  return (
    <Collapsible onOpenChange={setToggled} open={open}>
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
