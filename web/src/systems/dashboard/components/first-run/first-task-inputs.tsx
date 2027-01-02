import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { useId, useState, type ReactNode } from "react";
import { ClipboardPaste, FolderTree } from "@compozy/ui/icons";

import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  MetadataList,
  Pill,
  Textarea,
} from "@compozy/ui";

import { ProviderLogo } from "@/systems/settings/components/provider-logo";

import type { FirstTaskPreviewModel } from "../../hooks/use-first-run";
import { FIRST_TASK_TEXT_LIMIT } from "../../lib/first-run";
import { firstTaskReadsLine } from "../../lib/first-run-copy";

/** What the next run reads, who runs it, and its limit. */
export function FirstTaskScopeCard({
  preview,
  projectName,
}: {
  preview: FirstTaskPreviewModel;
  projectName: string | null;
}) {
  const locale = useLocale();
  const { option, provider } = preview;
  const pasted = option.input === "text";
  const Source = pasted ? ClipboardPaste : FolderTree;
  return (
    <MetadataList className="gap-y-0 rounded-lg bg-card shadow-card">
      <ScopeRow
        icon={<Source aria-hidden="true" className="size-4 text-muted-foreground" />}
        label={m.dashboard_first_row_reads({}, { locale })}
      >
        {pasted ? (
          m.dashboard_first_only_text({}, { locale })
        ) : (
          <ProjectReads
            key={preview.changed ? "changed" : "first"}
            preview={preview}
            projectName={projectName}
          />
        )}
      </ScopeRow>
      <ScopeRow
        icon={<ProviderLogo aria-hidden="true" className="size-4" provider={provider.id} />}
        label={m.dashboard_first_row_runs_with({}, { locale })}
      >
        {`${provider.name} · ${provider.model}`}
      </ScopeRow>
      <ScopeRow label={m.dashboard_first_row_time({}, { locale })}>
        {m.dashboard_first_time_limit({}, { locale })}
      </ScopeRow>
    </MetadataList>
  );
}

function ScopeRow({
  children,
  icon,
  label,
}: {
  children: ReactNode;
  icon?: ReactNode;
  label: string;
}) {
  return (
    <MetadataList.Row
      className="items-start border-b border-line-soft px-4 py-3 last:border-b-0"
      label={label}
      termProps={{ className: "leading-5" }}
      valueProps={{ className: "flex items-start gap-2 text-fg" }}
    >
      {icon ? <span className="flex h-5 shrink-0 items-center">{icon}</span> : null}
      <div className="min-w-0 flex-1 leading-5 text-pretty">{children}</div>
    </MetadataList.Row>
  );
}

/** The exact files: the count, and each path one click away. A changed list is open until closed. */
function ProjectReads({
  preview,
  projectName,
}: {
  preview: FirstTaskPreviewModel;
  projectName: string | null;
}) {
  const locale = useLocale();
  const [chosen, setChosen] = useState<boolean | null>(null);
  const open = chosen ?? preview.changed;
  const { reads } = preview.option;
  return (
    <Collapsible onOpenChange={setChosen} open={open}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span>
          {firstTaskReadsLine(
            { count: reads.length, fileBytes: preview.catalog.file_bytes, projectName },
            locale
          )}
        </span>
        {reads.length > 0 ? (
          <CollapsibleTrigger
            render={<Button className="-my-1 -ms-2" size="xs" type="button" variant="ghost" />}
          >
            {open
              ? m.dashboard_first_hide_files({}, { locale })
              : m.dashboard_first_show_files({}, { locale })}
          </CollapsibleTrigger>
        ) : null}
      </div>
      <CollapsibleContent>
        <ul className="flex flex-col gap-1 pt-2.5">
          {reads.map(path => (
            <li
              className="flex items-start gap-2 font-mono text-mono-id text-muted-foreground"
              key={path}
            >
              <span className="min-w-0 wrap-anywhere">{path}</span>
              {preview.newReads.has(path) ? (
                <Pill size="sm" tone="neutral">
                  {m.dashboard_first_new_file({}, { locale })}
                </Pill>
              ) : null}
            </li>
          ))}
        </ul>
      </CollapsibleContent>
    </Collapsible>
  );
}

export function FirstTaskText({ text, onText }: { text: string; onText: (text: string) => void }) {
  const locale = useLocale();
  const id = useId();
  return (
    <div className="flex flex-col gap-2">
      <label className="text-small-body font-medium text-fg" htmlFor={id}>
        {m.dashboard_first_text_label({}, { locale })}
      </label>
      <Textarea
        aria-describedby={`${id}-count`}
        className="min-h-32"
        id={id}
        maxLength={FIRST_TASK_TEXT_LIMIT}
        onChange={event => onText(event.target.value)}
        placeholder={m.dashboard_first_text_placeholder({}, { locale })}
        value={text}
      />
      <p className="text-meta text-subtle tabular-nums" id={`${id}-count`}>
        {m.dashboard_first_text_count(
          {
            used: text.length.toLocaleString(locale),
            limit: FIRST_TASK_TEXT_LIMIT.toLocaleString(locale),
          },
          { locale }
        )}
      </p>
    </div>
  );
}
