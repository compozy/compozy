import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useState } from "react";
import {
  Button,
  CommandEmpty,
  CommandItem,
  CommandList,
  CommandSelect,
  CommandSelectChip,
  CommandSelectChipStrip,
  CommandSelectShell,
  CommandSelectTrigger,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  ListingToolbar,
  PillGroup,
  SearchInput,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Spinner,
} from "@compozy/ui";
import { Download } from "@compozy/ui/icons";
import type { BrowserJournalFacets, BrowserJournalFilters } from "../types";
import { browserJournalKind } from "./browser-journal-kind";
import { JournalTime } from "./browser-journal-time";
import { rangeLabel, type JournalRange } from "../lib/browser-journal-range";
import { BrowserSiteIcon } from "./browser-site-icon";

export interface JournalFilters extends JournalRange {
  outcome?: "failed";
  q?: string;
  actor_kind?: BrowserJournalFilters["actor_kind"];
  kind?: string;
  tab_id?: string;
  session_id?: string;
}
export type ExportFormat = "markdown-zip" | "json-zip";
type Choice = BrowserJournalFacets["tabs"][number] & {
  icon?: string;
  detail?: string;
};
export interface ToolbarProps {
  filters: JournalFilters;
  onChange: (filters: JournalFilters) => void;
  tabs: Choice[];
  sessions: Choice[];
  kinds: Choice[];
  actors: Choice[];
  outcomes?: BrowserJournalFacets["outcomes"];
  noFacets?: boolean;
  exporting?: boolean;
  onExport?: (format: ExportFormat) => void;
}
function JournalFacet({
  name,
  options,
  value,
  onChange,
}: {
  name: "Tab" | "Session";
  options: Choice[];
  value?: string;
  onChange: (value?: string) => void;
}) {
  const locale = useLocale();

  const [open, setOpen] = useState(false);
  const facetLabel =
    name === "Tab" ? m.browser_tab({}, { locale }) : m.browser_session({}, { locale });
  const selected = options.find(item => item.value === value);
  return (
    <CommandSelect open={open} onOpenChange={setOpen}>
      <CommandSelectTrigger
        className="h-control-compact w-auto max-w-44"
        // Without a value the trigger shows the name of the filter itself.
        fieldLabel={selected ? facetLabel : undefined}
        selected={Boolean(value)}
        label={selected?.label ?? facetLabel}
      />
      <CommandSelectShell
        className="w-80"
        inputPlaceholder={
          name === "Tab"
            ? m.browser_search_tabs({}, { locale })
            : m.browser_search_sessions({}, { locale })
        }
      >
        <CommandList>
          <CommandEmpty>{m.browser_no_matches({}, { locale })}</CommandEmpty>
          <CommandItem
            value="all"
            onSelect={() => {
              onChange(undefined);
              setOpen(false);
            }}
          >
            {name === "Tab"
              ? m.browser_all_tabs({}, { locale })
              : m.browser_all_sessions({}, { locale })}
          </CommandItem>
          {options.map(item => (
            <CommandItem
              key={item.value}
              value={item.value}
              keywords={[item.label, item.detail ?? ""]}
              onSelect={() => {
                onChange(item.value);
                setOpen(false);
              }}
            >
              {name === "Tab" && <BrowserSiteIcon src={item.icon} />}
              <span className="min-w-0 flex-1">
                <span className="block truncate">{item.label}</span>
                {item.detail && (
                  <span className="block truncate text-meta text-subtle">{item.detail}</span>
                )}
              </span>
              <span className="tabular-nums text-muted-foreground">{item.count}</span>
            </CommandItem>
          ))}
        </CommandList>
      </CommandSelectShell>
    </CommandSelect>
  );
}

function journalChips(
  { filters: f, tabs, sessions }: Pick<ToolbarProps, "filters" | "tabs" | "sessions">,
  locale: Locale = getLocale()
) {
  const chips: { name: string; label: string; clear: JournalFilters }[] = [];
  if (f.q)
    chips.push({ name: m.browser_search({}, { locale }), label: f.q, clear: { q: undefined } });
  if (f.actor_kind)
    chips.push({
      name: m.browser_actor({}, { locale }),
      label:
        f.actor_kind === "human" ? m.browser_you({}, { locale }) : m.browser_agents({}, { locale }),
      clear: { actor_kind: undefined },
    });
  if (f.tab_id)
    chips.push({
      name: m.browser_tab({}, { locale }),
      label: tabs.find(t => t.value === f.tab_id)?.label ?? m.browser_selected_tab({}, { locale }),
      clear: { tab_id: undefined },
    });
  if (f.session_id)
    chips.push({
      name: m.browser_session({}, { locale }),
      label:
        sessions.find(t => t.value === f.session_id)?.label ??
        m.browser_selected_session({}, { locale }),
      clear: { session_id: undefined },
    });
  if (f.outcome)
    chips.push({
      name: m.browser_outcome({}, { locale }),
      label: m.browser_errors({}, { locale }),
      clear: { outcome: undefined },
    });
  if (f.kind)
    chips.push({
      name: m.browser_event({}, { locale }),
      label: browserJournalKind(f.kind, locale).label,
      clear: { kind: undefined },
    });
  if (f.since || f.until)
    chips.push({
      name: m.browser_time({}, { locale }),
      label: rangeLabel(f, locale),
      clear: { preset: undefined, since: undefined, until: undefined },
    });
  return chips;
}
function JournalCatalogFilters(props: ToolbarProps) {
  const locale = useLocale();

  const { filters: f, tabs, sessions, kinds, actors, onChange } = props;
  const update = (next: JournalFilters) => onChange({ ...f, ...next });
  const error = f.outcome === "failed";
  const errors = props.outcomes?.find(o => o.value === "failed")?.count;
  const count = (kind: string) => actors.find(a => a.value === kind)?.count;
  return (
    <>
      <SearchInput
        containerClassName="min-w-40 flex-1"
        aria-label={m.browser_search_the_journal({}, { locale })}
        placeholder={m.browser_search_the_journal({}, { locale })}
        value={f.q ?? ""}
        onChange={q => update({ q: q || undefined })}
      />
      <PillGroup
        size="sm"
        aria-label={m.browser_filter_by_actor({}, { locale })}
        value={f.actor_kind ?? "all"}
        items={[
          { label: m.browser_all({}, { locale }), value: "all" },
          { label: m.browser_agents({}, { locale }), value: "agent", badge: count("agent") },
          { label: m.browser_you({}, { locale }), value: "human", badge: count("human") },
        ]}
        onChange={value =>
          update({ actor_kind: value === "agent" || value === "human" ? value : undefined })
        }
      />
      <Button
        variant="outline"
        size="xs"
        aria-pressed={error}
        onClick={() => update({ outcome: error ? undefined : "failed" })}
      >
        {m.browser_errors({}, { locale })}
        {errors ? <span className="font-normal tabular-nums text-subtle">{errors}</span> : null}
      </Button>
      <JournalFacet
        name="Tab"
        options={tabs}
        value={f.tab_id}
        onChange={tab_id => update({ tab_id })}
      />
      <JournalFacet
        name="Session"
        options={sessions}
        value={f.session_id}
        onChange={session_id => update({ session_id })}
      />
      <Select value={f.kind ?? ""} onValueChange={kind => update({ kind: kind || undefined })}>
        <SelectTrigger
          size="sm"
          aria-label={m.browser_event_kind({}, { locale })}
          className="max-w-44"
        >
          <SelectValue>
            {f.kind ? browserJournalKind(f.kind, locale).label : m.browser_event({}, { locale })}
          </SelectValue>
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="">{m.browser_all_events({}, { locale })}</SelectItem>
          {kinds.map(k => {
            const { icon: Icon, label } = browserJournalKind(k.value, locale);
            return (
              <SelectItem key={k.value} value={k.value}>
                <Icon />
                {label} · {k.count}
              </SelectItem>
            );
          })}
        </SelectContent>
      </Select>
    </>
  );
}

export function JournalToolbar(props: ToolbarProps) {
  const locale = useLocale();

  const { filters: f, onChange, onExport, exporting } = props;
  const update = (next: JournalFilters) => onChange({ ...f, ...next });
  const chips = journalChips(props, locale);
  const clear = () => onChange({});
  return (
    <div className="sticky top-0 z-10 space-y-2 border-b border-line bg-canvas px-4 py-3">
      <ListingToolbar>
        <ListingToolbar.Leading className="min-w-0 flex-wrap">
          {!props.noFacets && <JournalCatalogFilters {...props} />}
          <JournalTime range={f} onChange={update} />
          {chips.length > 0 && (
            <Button variant="ghost" size="sm" onClick={clear}>
              {m.browser_clear_filters({}, { locale })}
            </Button>
          )}
        </ListingToolbar.Leading>
        {onExport && (
          <ListingToolbar.Trailing>
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <Button variant="secondary" size="sm" disabled={exporting}>
                    {exporting ? (
                      <>
                        <Spinner />
                        {m.browser_exporting({}, { locale })}
                      </>
                    ) : (
                      <>
                        <Download />
                        {m.browser_export({}, { locale })}
                      </>
                    )}
                  </Button>
                }
              />
              <DropdownMenuContent align="end">
                <DropdownMenuItem onClick={() => onExport("markdown-zip")}>
                  {m.browser_markdown_zip_label({}, { locale })}
                </DropdownMenuItem>
                <DropdownMenuItem onClick={() => onExport("json-zip")}>
                  {m.browser_json_zip_label({}, { locale })}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </ListingToolbar.Trailing>
        )}
      </ListingToolbar>
      {chips.length > 0 && (
        <CommandSelectChipStrip>
          {chips.map(chip => (
            <CommandSelectChip
              key={Object.keys(chip.clear)[0]}
              aria-label={m.browser_remove_name_filter(
                { name: chip.name.toLocaleLowerCase(locale) },
                { locale }
              )}
              onRemove={() => update(chip.clear)}
            >
              {chip.label}
            </CommandSelectChip>
          ))}
        </CommandSelectChipStrip>
      )}
    </div>
  );
}
