import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { Webhook } from "@compozy/ui/icons";
import { useState } from "react";

import {
  buildHooksDisplayRows,
  SettingsGroup,
  type HookCatalogEntry,
  type HookDisplayRow,
  type SettingsHookEntry,
} from "@/systems/settings";
import {
  buttonVariants,
  Empty,
  foldSearchText,
  searchTextIncludes,
  ListingRow,
  Pill,
  PillGroup,
  SearchInput,
  Spinner,
  Switch,
} from "@compozy/ui";

const HOOKS_DOCS_URL = "https://compozy.com/docs/hooks";

interface HooksSectionProps {
  hasProjectHooks?: boolean;
  hooks: SettingsHookEntry[];
  catalogHooks?: HookCatalogEntry[];
  pendingHookName: string | null;
  hookError: string | null;
  canMutate: boolean;
  onToggle: (entry: SettingsHookEntry, nextEnabled: boolean) => void;
}

type HookStateFilter = "all" | "on" | "off";

function hookMatches(row: HookDisplayRow, query: string, state: HookStateFilter): boolean {
  const isActiveEnabled = row.retirement === null && row.enabled;
  if (state === "on" && !isActiveEnabled) return false;
  if (state === "off" && isActiveEnabled) return false;
  const needle = foldSearchText(query.trim());
  if (!needle) return true;
  return [row.name, row.event, row.retirement?.replacement ?? ""].some(text =>
    searchTextIncludes(text, needle)
  );
}

export function HooksSection({
  hooks,
  hasProjectHooks = false,
  catalogHooks = [],
  pendingHookName,
  hookError,
  canMutate,
  onToggle,
}: HooksSectionProps) {
  const locale = useLocale();

  const [query, setQuery] = useState("");
  const [stateFilter, setStateFilter] = useState<HookStateFilter>("all");
  const rows = buildHooksDisplayRows(hooks, catalogHooks, locale);
  const visible = rows.filter(row => hookMatches(row, query, stateFilter));
  const isFiltered = query.trim() !== "" || stateFilter !== "all";
  if (hasProjectHooks && rows.length === 0 && !hookError) return null;

  return (
    <SettingsGroup
      bare
      data-testid="settings-page-hooks-section"
      title={m.web_routes_lifecycle_hooks({}, { locale })}
      description={m.web_routes_restart_compozyos_to_re_read_hook_declarations_enablement(
        {},
        { locale }
      )}
    >
      {hookError ? (
        <span
          className="text-form-hint text-destructive"
          data-testid="settings-page-hooks-error-message"
        >
          {hookError}
        </span>
      ) : null}
      {rows.length === 0 ? (
        <Empty
          icon={Webhook}
          title={m.web_routes_no_hooks_yet({}, { locale })}
          description={m.web_routes_hooks_are_added_in_your_settings_file({}, { locale })}
          framed
          action={
            <a
              className={buttonVariants({ size: "sm", variant: "secondary" })}
              href={HOOKS_DOCS_URL}
              rel="noreferrer"
              target="_blank"
            >
              {m.web_routes_read_the_docs({}, { locale })}
            </a>
          }
          data-testid="settings-page-hooks-empty"
        />
      ) : (
        <div className="flex flex-col gap-3">
          <div
            className="flex flex-wrap items-center gap-2"
            data-testid="settings-page-hooks-listbar"
          >
            <bdi className="text-small-body text-subtle">
              {m.web_routes_registered({}, { locale })}
              <span className="font-medium text-muted-foreground">{rows.length}</span>
            </bdi>
            <SearchInput
              aria-label={m.web_routes_search_hooks_events({}, { locale })}
              containerClassName="w-56"
              data-testid="settings-page-hooks-search"
              onChange={setQuery}
              placeholder={m.web_routes_search_hooks_events({}, { locale })}
              value={query}
            />
            <span className="ms-auto">
              <PillGroup<HookStateFilter>
                aria-label={m.web_routes_filter_hooks_by_state({}, { locale })}
                items={[
                  {
                    value: "all",
                    label: m.web_routes_all({}, { locale }),
                    testId: "settings-page-hooks-filter-all",
                  },
                  {
                    value: "on",
                    label: m.web_routes_on({}, { locale }),
                    testId: "settings-page-hooks-filter-on",
                  },
                  {
                    value: "off",
                    label: m.web_routes_off({}, { locale }),
                    testId: "settings-page-hooks-filter-off",
                  },
                ]}
                onChange={setStateFilter}
                size="sm"
                value={stateFilter}
              />
            </span>
          </div>
          <ul
            className="overflow-hidden rounded-lg bg-card shadow-card"
            data-testid="settings-page-hooks-list"
          >
            {visible.map(row => (
              <li className="border-b border-line-soft last:border-b-0" key={row.name}>
                <HookRow
                  row={row}
                  pending={pendingHookName === row.name}
                  canMutate={canMutate}
                  onToggle={onToggle}
                />
              </li>
            ))}
            {visible.length === 0 ? (
              <li
                className="px-4 py-3 text-form-label text-subtle"
                data-testid="settings-page-hooks-filter-empty"
              >
                {isFiltered
                  ? m.web_routes_no_hooks_match_the_current_filter({}, { locale })
                  : m.web_routes_no_hooks_yet_9({}, { locale })}
              </li>
            ) : null}
          </ul>
        </div>
      )}
    </SettingsGroup>
  );
}

function HookRowMeta({ row }: { row: HookDisplayRow }) {
  const matcherSummary = summarizeMatcher(row.matcher);
  const { retirement } = row;
  const retirementClass = retirement?.isSafetyHook
    ? "max-w-[64ch] text-form-hint text-attn"
    : "max-w-[64ch] text-form-hint text-muted-foreground";

  return (
    <ListingRow.Main className="flex flex-col gap-1">
      <ListingRow.Title mono>{row.name}</ListingRow.Title>
      <span className="flex min-w-0 flex-wrap items-center gap-1.5">
        <Pill mono size="xs" tone="neutral">
          {row.event}
        </Pill>
        <span className="font-mono text-mono-id text-muted-foreground">{row.mode}</span>
        {matcherSummary ? (
          <span
            className="min-w-0 font-mono text-mono-id wrap-anywhere whitespace-normal text-subtle"
            data-testid={`settings-page-hooks-row-${row.name}-matcher`}
          >
            <bdi dir="ltr">{matcherSummary}</bdi>
          </span>
        ) : null}
        {row.commandLine ? (
          <span className="min-w-0 font-mono text-mono-id wrap-anywhere whitespace-normal text-subtle">
            <bdi dir="ltr">{row.commandLine}</bdi>
          </span>
        ) : null}
      </span>
      {retirement ? (
        <span
          className={retirementClass}
          data-testid={`settings-page-hooks-row-${row.name}-retired`}
        >
          <bdi>{retirement.note}</bdi>
        </span>
      ) : null}
    </ListingRow.Main>
  );
}

function HookRowTrail({
  row,
  pending,
  canMutate,
  onToggle,
}: {
  row: HookDisplayRow;
  pending: boolean;
  canMutate: boolean;
  onToggle: (entry: SettingsHookEntry, nextEnabled: boolean) => void;
}) {
  const locale = useLocale();

  const { retirement, settingsEntry } = row;
  if (retirement) {
    return (
      <Pill
        data-testid={`settings-page-hooks-row-${row.name}-retired-badge`}
        form="hollow"
        size="xs"
        tone={retirement.isSafetyHook ? "attn" : "neutral"}
      >
        {retirement.isSafetyHook
          ? m.web_routes_safety_hook_retired({}, { locale })
          : m.web_routes_retired({}, { locale })}
      </Pill>
    );
  }
  if (!settingsEntry) return null;
  return (
    <>
      {pending ? <Spinner className="size-3 text-subtle" /> : null}
      <Switch
        aria-label={m.web_routes_toggle_hook_name({ name: row.name }, { locale })}
        checked={row.enabled}
        data-testid={`settings-page-hooks-row-${row.name}-toggle`}
        disabled={pending || !canMutate}
        onCheckedChange={checked => onToggle(settingsEntry, checked)}
      />
    </>
  );
}

function HookRow({
  row,
  pending,
  canMutate,
  onToggle,
}: {
  row: HookDisplayRow;
  pending: boolean;
  canMutate: boolean;
  onToggle: (entry: SettingsHookEntry, nextEnabled: boolean) => void;
}) {
  return (
    <ListingRow
      className="border-b-0 py-2.5"
      data-testid={`settings-page-hooks-row-${row.name}`}
      interactive={false}
    >
      <ListingRow.Icon>
        <Webhook className="size-3.5" />
      </ListingRow.Icon>
      <HookRowMeta row={row} />
      <ListingRow.Trail className="flex-wrap justify-end gap-2">
        <HookRowTrail canMutate={canMutate} onToggle={onToggle} pending={pending} row={row} />
      </ListingRow.Trail>
    </ListingRow>
  );
}

function summarizeMatcher(matcher: SettingsHookEntry["declaration"]["matcher"]): string {
  const entries = Object.entries(matcher).filter(
    ([, value]) => value !== undefined && value !== null && value !== ""
  );
  if (entries.length === 0) return "";
  return entries
    .map(([key, value]) =>
      typeof value === "object" ? `${key}=${JSON.stringify(value)}` : `${key}=${String(value)}`
    )
    .join(" · ");
}
