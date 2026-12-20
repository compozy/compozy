import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { ChevronDown, Folder, X } from "@compozy/ui/icons";

import {
  Button,
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Pill,
  Skeleton,
  SkeletonText,
  Switch,
} from "@compozy/ui";

import type { SkillSourceRootView, SkillSourceView } from "../lib/skill-sources-view";
import { SettingsSkillSourceDiagnostics } from "./settings-skill-source-diagnostics";

const SOURCE_ROW_CLASS = "flex min-w-0 flex-col border-b border-line last:border-b-0";
const SOURCE_SUMMARY_CLASS =
  "flex min-h-11 min-w-0 flex-wrap items-center gap-x-2 gap-y-1 px-3 py-1";

interface SettingsSkillSourceRowProps {
  source: SkillSourceView;
  disabled: boolean;
  onToggle?: (enabled: boolean) => void;
  onRemove?: () => void;
}

/**
 * Tone of a root's state sentence. An absent folder is a normal state and takes
 * no signal colour; a folder we could not read is a failure; a measured folder
 * only carries a sentence when the scan was cut short.
 */
const STATE_LABEL_TONE = {
  absent: "text-subtle",
  unreadable: "text-destructive",
  measured: "text-warning",
  unavailable: "text-subtle",
} as const;

/**
 * One source, one line. Folder paths and their measured state live behind the
 * disclosure so a machine with a dozen sources still reads as a list rather than
 * a wall. Degraded state stays visible on the closed line.
 */
export function SettingsSkillSourceRow({
  source,
  disabled,
  onToggle,
  onRemove,
}: SettingsSkillSourceRowProps) {
  const locale = useLocale();

  const testId = `settings-page-skills-source-${source.slug}`;
  return (
    <Collapsible className={SOURCE_ROW_CLASS} data-testid={testId}>
      <div className={SOURCE_SUMMARY_CLASS}>
        <CollapsibleTrigger
          className={cn(
            "group/skill-source flex min-w-[min(100%,--spacing(36))] flex-1 flex-wrap items-center gap-x-2 gap-y-1 py-2 text-start",
            "rounded-sm focus-visible:shadow-focus-ring focus-visible:outline-none"
          )}
          data-testid={`${testId}-disclosure`}
          type="button"
        >
          <ChevronDown
            aria-hidden="true"
            className={cn(
              "size-3.5 shrink-0 -rotate-90 text-faint",
              "transition-transform duration-base motion-reduce:transition-none in-[html[data-reduce-motion=true]]:transition-none group-data-panel-open/skill-source:rotate-0"
            )}
          />
          <span className="min-w-0 wrap-anywhere text-body text-fg">{source.label}</span>
          {source.isCustom ? (
            <Pill size="xs">{m.settings_forms_custom({}, { locale })}</Pill>
          ) : null}
          {source.hasUnreadableRoot ? (
            <Pill size="xs" tone="destructive" data-testid={`${testId}-unreadable`}>
              {m.settings_forms_cant_read({}, { locale })}
            </Pill>
          ) : null}
          {source.hasTruncatedRoot ? (
            <Pill size="xs" tone="warning" data-testid={`${testId}-truncated`}>
              {m.settings_forms_partial_scan({}, { locale })}
            </Pill>
          ) : null}
        </CollapsibleTrigger>
        <div className="ms-auto flex min-w-0 flex-wrap items-center justify-end gap-2">
          {source.totalLabel !== null ? (
            <Pill size="xs" data-testid={`${testId}-count`}>
              {source.totalLabel}
            </Pill>
          ) : null}
          {source.alwaysOn ? (
            <Pill size="xs" data-testid={`${testId}-always-on`}>
              {m.settings_forms_always_on({}, { locale })}
            </Pill>
          ) : null}
          {onToggle ? (
            <Switch
              aria-label={m.settings_forms_enable_label({ label: source.label }, { locale })}
              checked={source.enabled}
              data-testid={`${testId}-toggle`}
              disabled={disabled}
              onCheckedChange={onToggle}
            />
          ) : null}
          {onRemove ? (
            <Button
              aria-label={m.settings_forms_remove_label({ label: source.label }, { locale })}
              data-testid={`${testId}-remove`}
              disabled={disabled}
              onClick={onRemove}
              size="sm"
              type="button"
              variant="ghost"
            >
              <X aria-hidden="true" />
            </Button>
          ) : null}
        </div>
      </div>
      <CollapsibleContent>
        <div className="flex flex-col gap-0.5 px-3 pb-2">
          {source.roots.map(root => (
            <SkillSourceRootLine key={root.rootId} root={root} testId={testId} />
          ))}
        </div>
      </CollapsibleContent>
    </Collapsible>
  );
}

function SkillSourceRootLine({ root, testId }: { root: SkillSourceRootView; testId: string }) {
  const rootTestId = `${testId}-root-${root.rootId}`;
  return (
    <div className="flex min-w-0 flex-col">
      <div
        className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-1 py-1"
        data-testid={rootTestId}
      >
        <Folder aria-hidden="true" className="size-3 shrink-0 self-center text-faint" />
        <span className="min-w-0 flex-1 basis-36 font-mono text-mono-id wrap-anywhere text-muted-foreground">
          {root.path}
        </span>

        {root.stateLabel !== null ? (
          <span
            className={cn("shrink-0 text-form-hint", STATE_LABEL_TONE[root.state])}
            data-testid={`${rootTestId}-state`}
          >
            {root.stateLabel}
          </span>
        ) : null}
        {root.countLabel !== null ? (
          <span
            className="shrink-0 font-mono text-badge text-faint"
            data-testid={`${rootTestId}-count`}
          >
            {root.countLabel}
          </span>
        ) : null}
      </div>
      {root.diagnostics !== null ? (
        <SettingsSkillSourceDiagnostics
          diagnostics={root.diagnostics}
          testId={`${rootTestId}-diagnostics`}
        />
      ) : null}
    </div>
  );
}

/**
 * Source lines in skeleton form, one per entry of `rows` (stable ids, never copy): chevron, name,
 * count and switch. Siblings, so put them in the sources panel.
 */
export function SettingsSkillSourceRowSkeletons({ rows }: { rows: readonly string[] }) {
  return (
    <>
      {rows.map(row => (
        <div aria-hidden="true" className={SOURCE_ROW_CLASS} key={row}>
          <div className={SOURCE_SUMMARY_CLASS}>
            <div className="flex min-w-0 flex-1 items-center gap-2 py-2">
              <Skeleton className="size-3.5 shrink-0 rounded-xs" />
              <SkeletonText className="w-36 text-body" />
            </div>
            <div className="ms-auto flex min-w-0 flex-wrap items-center justify-end gap-2">
              <Skeleton className="h-pill-xs w-14 rounded-pill" />
              <Skeleton className="h-switch-default w-switch-default rounded-pill" />
            </div>
          </div>
        </div>
      ))}
    </>
  );
}
