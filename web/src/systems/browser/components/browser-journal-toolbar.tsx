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
  name: string;
  options: Choice[];
  value?: string;
  onChange: (value?: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const selected = options.find(item => item.value === value);
  return (
    <CommandSelect open={open} onOpenChange={setOpen}>
      <CommandSelectTrigger
        className="h-control-compact w-auto max-w-44"
        aria-label={name}
        selected={Boolean(value)}
        label={selected?.label ?? name}
      />
      <CommandSelectShell className="w-80" inputPlaceholder={"Search " + name.toLowerCase() + "s"}>
        <CommandList>
          <CommandEmpty>No matches</CommandEmpty>
          <CommandItem
            value="all"
            onSelect={() => {
              onChange(undefined);
              setOpen(false);
            }}
          >
            All {name.toLowerCase()}s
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

function journalChips({
  filters: f,
  tabs,
  sessions,
}: Pick<ToolbarProps, "filters" | "tabs" | "sessions">) {
  const chips: { name: string; label: string; clear: JournalFilters }[] = [];
  if (f.q) chips.push({ name: "Search", label: f.q, clear: { q: undefined } });
  if (f.actor_kind)
    chips.push({
      name: "Actor",
      label: f.actor_kind === "human" ? "You" : "Agents",
      clear: { actor_kind: undefined },
    });
  if (f.tab_id)
    chips.push({
      name: "Tab",
      label: tabs.find(t => t.value === f.tab_id)?.label ?? "Selected tab",
      clear: { tab_id: undefined },
    });
  if (f.session_id)
    chips.push({
      name: "Session",
      label: sessions.find(t => t.value === f.session_id)?.label ?? "Selected session",
      clear: { session_id: undefined },
    });
  if (f.outcome) chips.push({ name: "Outcome", label: "Errors", clear: { outcome: undefined } });
  if (f.kind)
    chips.push({
      name: "Event",
      label: browserJournalKind(f.kind).label,
      clear: { kind: undefined },
    });
  if (f.since || f.until)
    chips.push({
      name: "Time",
      label: rangeLabel(f),
      clear: { preset: undefined, since: undefined, until: undefined },
    });
  return chips;
}
function JournalCatalogFilters(props: ToolbarProps) {
  const { filters: f, tabs, sessions, kinds, actors, onChange } = props;
  const update = (next: JournalFilters) => onChange({ ...f, ...next });
  const error = f.outcome === "failed";
  const errors = props.outcomes?.find(o => o.value === "failed")?.count;
  const count = (kind: string) => actors.find(a => a.value === kind)?.count;
  return (
    <>
      <SearchInput
        containerClassName="min-w-40 flex-1"
        aria-label="Search the journal"
        placeholder="Search the journal"
        value={f.q ?? ""}
        onChange={q => update({ q: q || undefined })}
      />
      <PillGroup
        size="sm"
        aria-label="Filter by actor"
        value={f.actor_kind ?? "all"}
        items={[
          { label: "All", value: "all" },
          { label: "Agents", value: "agent", badge: count("agent") },
          { label: "You", value: "human", badge: count("human") },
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
        Errors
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
        <SelectTrigger size="sm" aria-label="Event kind" className="max-w-44">
          <SelectValue>{f.kind ? browserJournalKind(f.kind).label : "Event"}</SelectValue>
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="">All events</SelectItem>
          {kinds.map(k => {
            const { icon: Icon, label } = browserJournalKind(k.value);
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
  const { filters: f, onChange, onExport, exporting } = props;
  const update = (next: JournalFilters) => onChange({ ...f, ...next });
  const chips = journalChips(props);
  const clear = () => onChange({});
  return (
    <div className="sticky top-0 z-10 space-y-2 border-b border-line bg-canvas px-4 py-3">
      <ListingToolbar>
        <ListingToolbar.Leading className="min-w-0 flex-wrap">
          {!props.noFacets && <JournalCatalogFilters {...props} />}
          <JournalTime range={f} onChange={update} />
          {chips.length > 0 && (
            <Button variant="ghost" size="sm" onClick={clear}>
              Clear filters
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
                        Exporting…
                      </>
                    ) : (
                      <>
                        <Download />
                        Export
                      </>
                    )}
                  </Button>
                }
              />
              <DropdownMenuContent align="end">
                <DropdownMenuItem onClick={() => onExport("markdown-zip")}>
                  Markdown (.zip)
                </DropdownMenuItem>
                <DropdownMenuItem onClick={() => onExport("json-zip")}>
                  JSON (.zip)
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
              key={chip.name}
              aria-label={"Remove " + chip.name.toLowerCase() + " filter"}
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
