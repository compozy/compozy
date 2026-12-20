import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { ChevronDown, RefreshCw } from "@compozy/ui/icons";

import {
  Button,
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Eyebrow,
  MonoId,
  Pill,
  PropertyRow,
  Skeleton,
  SkeletonText,
  Spinner,
  Switch,
  Time,
} from "@compozy/ui";

import type { MarketplaceSource } from "@/systems/marketplace";

import {
  marketplaceSourceCountLabel,
  marketplaceSourceNoun,
  marketplaceSourceDegraded,
  marketplaceSourceDegradedSentence,
  marketplaceSourceOrigin,
  marketplaceSourcePluginsLine,
  marketplaceSourceReason,
  marketplaceSourceTestId,
  marketplaceSourceWasRead,
} from "./marketplace-source-labels";

const SOURCE_ROW_CLASS = "flex min-w-0 flex-col border-b border-line last:border-b-0";
const SOURCE_SUMMARY_CLASS =
  "flex min-h-11 min-w-0 flex-wrap items-center gap-x-2 gap-y-1 px-3 py-1";
const SOURCE_SKELETON_ROWS = ["catalog", "official", "preset", "custom"] as const;

export interface MarketplaceSourceRowProps {
  source: MarketplaceSource;
  /** A mutation for this row is in flight; its controls wait. */
  pending: boolean;
  /** Absent for the always-on feed. */
  onToggle?: (enabled: boolean) => void;
  onRefresh: () => void;
  /** Present for custom sources only — presets are turned off, never removed. */
  onRemove?: () => void;
}

/**
 * One source, one 44px line: chevron · name · custom pill · degraded pill · count · switch. The
 * origin, document, last read, counts, reason, and diagnostics live behind the disclosure so a
 * dozen marketplaces still read as a list. A degraded source stays visible on the closed line.
 */
export function MarketplaceSourceRow({
  source,
  pending,
  onToggle,
  onRefresh,
  onRemove,
}: MarketplaceSourceRowProps) {
  const testId = marketplaceSourceTestId(source.name);

  return (
    <Collapsible className={SOURCE_ROW_CLASS} data-state-word={source.state} data-testid={testId}>
      <MarketplaceSourceSummary source={source} pending={pending} onToggle={onToggle} />
      <MarketplaceSourceDetails
        source={source}
        pending={pending}
        onRefresh={onRefresh}
        onRemove={onRemove}
      />
    </Collapsible>
  );
}

/** Daemon diagnostics under the reason: one reported message per line, its code in micro mono. */
function MarketplaceSourceDiagnostics({
  diagnostics,
  testId,
}: {
  diagnostics: MarketplaceSource["diagnostics"];
  testId: string;
}) {
  const locale = useLocale();

  return (
    <div className="flex min-w-0 flex-col gap-1 py-1" data-testid={`${testId}-diagnostics`}>
      <Eyebrow>{m.settings_forms_diagnostics({}, { locale })}</Eyebrow>
      <ul className="flex min-w-0 flex-col gap-0.5">
        {diagnostics.map(diagnostic => (
          <li
            className="flex min-w-0 flex-wrap items-baseline gap-x-2 text-form-hint text-muted-foreground"
            key={diagnostic.id || `${diagnostic.code}:${diagnostic.message}`}
          >
            <MonoId className="max-w-full text-subtle" preserveCase value={diagnostic.code} />
            <span className="min-w-0 wrap-anywhere">{diagnostic.message}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

function MarketplaceSourceSummary({
  source,
  pending,
  onToggle,
}: Pick<MarketplaceSourceRowProps, "source" | "pending" | "onToggle">) {
  const locale = useLocale();

  const testId = marketplaceSourceTestId(source.name);
  const degraded = marketplaceSourceDegraded(source);
  const wasRead = marketplaceSourceWasRead(source);
  const alwaysOn = source.kind === "feed";
  return (
    <div className={SOURCE_SUMMARY_CLASS}>
      <CollapsibleTrigger
        className={cn(
          "group/marketplace-source flex min-w-[min(100%,--spacing(36))] flex-1 flex-wrap items-center gap-x-2 gap-y-1 py-2 text-start",
          "rounded-sm focus-visible:shadow-focus-ring focus-visible:outline-none"
        )}
        data-testid={`${testId}-disclosure`}
        type="button"
      >
        <ChevronDown
          aria-hidden="true"
          className={cn(
            "size-3.5 shrink-0 -rotate-90 text-faint",
            "transition-transform duration-base motion-reduce:transition-none in-[html[data-reduce-motion=true]]:transition-none group-data-panel-open/marketplace-source:rotate-0"
          )}
        />
        <span className="min-w-0 wrap-anywhere text-body text-fg">{source.name}</span>
        {source.kind === "custom" ? (
          <Pill data-testid={`${testId}-custom`} form="hollow" size="xs">
            {m.settings_forms_custom({}, { locale })}
          </Pill>
        ) : null}
        {degraded ? (
          <Pill data-testid={`${testId}-degraded`} size="xs" tone="warning">
            {m.settings_forms_couldnt_refresh({}, { locale })}
          </Pill>
        ) : null}
      </CollapsibleTrigger>
      <div className="ms-auto flex min-w-0 flex-wrap items-center justify-end gap-2">
        {pending ? <Spinner aria-hidden="true" className="size-3 text-subtle" /> : null}
        {!source.enabled ? (
          <span className="text-form-hint text-subtle" data-testid={`${testId}-off`}>
            {m.settings_forms_source_off({}, { locale })}
          </span>
        ) : wasRead ? (
          <Pill data-testid={`${testId}-count`} size="xs">
            {marketplaceSourceCountLabel(source, locale)}
          </Pill>
        ) : null}
        {alwaysOn ? (
          <Pill data-testid={`${testId}-always-on`} size="xs">
            {m.settings_forms_always_on({}, { locale })}
          </Pill>
        ) : null}
        {onToggle ? (
          <Switch
            aria-label={m.settings_forms_list_name_in_the_marketplace(
              { name: source.name },
              { locale }
            )}
            checked={source.enabled}
            data-testid={`${testId}-toggle`}
            disabled={pending}
            onCheckedChange={onToggle}
            size="sm"
          />
        ) : null}
      </div>
    </div>
  );
}
function MarketplaceSourceDetails({
  source,
  pending,
  onRefresh,
  onRemove,
}: MarketplaceSourceRowProps) {
  const locale = useLocale();

  const testId = marketplaceSourceTestId(source.name);
  const origin = marketplaceSourceOrigin(source, locale);
  const degraded = marketplaceSourceDegraded(source);
  const wasRead = marketplaceSourceWasRead(source);
  const reason = marketplaceSourceReason(source);
  return (
    <CollapsibleContent>
      <div className="flex min-w-0 flex-col gap-1 pe-3 pb-2.5 ps-8.5 wrap-anywhere">
        <MarketplaceSourceRecoveryNotice source={source} />
        <PropertyRow
          data-testid={`${testId}-origin`}
          label={origin.label}
          mono
          valueTitle={origin.value}
        >
          {origin.value}
        </PropertyRow>
        {source.document_path ? (
          <PropertyRow
            data-testid={`${testId}-document`}
            label={m.settings_forms_document({}, { locale })}
            mono
          >
            {source.owner
              ? m.settings_forms_document_path_owner_owner(
                  { document_path: source.document_path, owner: source.owner },
                  { locale }
                )
              : source.document_path}
          </PropertyRow>
        ) : null}
        <PropertyRow
          data-testid={`${testId}-last-read`}
          label={m.settings_forms_last_read({}, { locale })}
        >
          {source.last_read_at ? (
            <Time iso={source.last_read_at} />
          ) : (
            m.settings_forms_marketplace_never_read({}, { locale })
          )}
        </PropertyRow>
        {wasRead ? (
          <PropertyRow
            data-testid={`${testId}-plugins`}
            label={m.settings_forms_plugins({}, { locale })}
          >
            {marketplaceSourcePluginsLine(source, locale)}
          </PropertyRow>
        ) : null}
        {degraded && reason ? (
          <PropertyRow
            data-testid={`${testId}-reason`}
            label={m.settings_forms_reason({}, { locale })}
            mono
          >
            {reason}
          </PropertyRow>
        ) : null}
        {source.diagnostics.length > 0 ? (
          <MarketplaceSourceDiagnostics diagnostics={source.diagnostics} testId={testId} />
        ) : null}
        <MarketplaceSourceActions
          source={source}
          pending={pending}
          onRefresh={onRefresh}
          onRemove={onRemove}
        />
      </div>
    </CollapsibleContent>
  );
}
function MarketplaceSourceActions({
  source,
  pending,
  onRefresh,
  onRemove,
}: MarketplaceSourceRowProps) {
  const locale = useLocale();

  const testId = marketplaceSourceTestId(source.name);
  const degraded = marketplaceSourceDegraded(source);
  const wasRead = marketplaceSourceWasRead(source);
  return (
    <div className="flex flex-wrap items-center gap-1 pt-1.5">
      {source.enabled ? (
        <Button
          data-testid={`${testId}-refresh`}
          disabled={pending}
          onClick={onRefresh}
          size="sm"
          type="button"
          variant="ghost"
        >
          <RefreshCw aria-hidden="true" />
          {degraded
            ? m.settings_forms_try_again({}, { locale })
            : m.settings_forms_refresh_now({}, { locale })}
        </Button>
      ) : null}
      {source.enabled && wasRead && source.plugins > 0 ? (
        <Button
          data-testid={`${testId}-show`}
          nativeButton={false}
          render={<Link to="/marketplace" />}
          size="sm"
          variant="ghost"
        >
          {m.settings_forms_show_in_marketplace({}, { locale })}
        </Button>
      ) : null}
      {onRemove ? (
        <Button
          className="text-destructive hover:text-destructive"
          data-testid={`${testId}-remove`}
          disabled={pending}
          onClick={onRemove}
          size="sm"
          type="button"
          variant="ghost"
        >
          {m.settings_forms_remove({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

function MarketplaceSourceRecoveryNotice({ source }: Pick<MarketplaceSourceRowProps, "source">) {
  const locale = useLocale();

  const testId = marketplaceSourceTestId(source.name);
  const origin = marketplaceSourceOrigin(source, locale);
  const degraded = marketplaceSourceDegraded(source);
  const wasRead = marketplaceSourceWasRead(source);
  return (
    <>
      {degraded ? (
        <p className="text-small-body text-fg" data-testid={`${testId}-sentence`}>
          <span className="font-medium">
            {marketplaceSourceDegradedSentence(source, origin, locale)}
          </span>
          {wasRead && source.plugins > 0 ? (
            <>
              {" "}
              {m.settings_forms_its({}, { locale })}
              {marketplaceSourceCountLabel(source, locale)}
              {m.settings_forms_still_show_in_the_marketplace_from_the_last({}, { locale })}
              {source.last_read_at ? <Time iso={source.last_read_at} /> : null}.
            </>
          ) : null}
        </p>
      ) : null}
      {!source.enabled && !wasRead ? (
        <p className="text-small-body text-muted-foreground" data-testid={`${testId}-sentence`}>
          {m.settings_forms_turn_it_on_to_read_its_plugin_list({}, { locale })}{" "}
          {marketplaceSourceNoun(origin, locale)}
          {m.settings_forms_until_then({}, { locale })}
        </p>
      ) : null}
    </>
  );
}

/**
 * The marketplace source rows in skeleton form: the closed 44px line of chevron, name, count and
 * switch, with a placeholder where each goes. Siblings, so put them in the sources list and wrap
 * the area in a `SkeletonRegion`.
 */
export function MarketplaceSourceRowSkeletons() {
  return (
    <>
      {SOURCE_SKELETON_ROWS.map(row => (
        <div aria-hidden="true" className={SOURCE_ROW_CLASS} key={row}>
          <div className={SOURCE_SUMMARY_CLASS}>
            <div className="flex min-w-0 flex-1 items-center gap-2 py-2">
              <Skeleton className="size-3.5 shrink-0 rounded-xs" />
              <SkeletonText className="w-40 text-body" />
            </div>
            <div className="ms-auto flex min-w-0 flex-wrap items-center justify-end gap-2">
              <Skeleton className="h-pill-xs w-14 rounded-pill" />
              <Skeleton className="h-switch-sm w-switch-sm rounded-pill" />
            </div>
          </div>
        </div>
      ))}
    </>
  );
}
