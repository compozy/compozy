/**
 * The filters of a search. The Filter button, its menu and the chips are those of the session
 * list. Typed `key:value` words become the same chips.
 */
import {
  Clock,
  FileText,
  Folder,
  FolderGit2,
  ListFilter,
  MessageSquare,
  Archive,
  SquareTerminal,
  TriangleAlert,
  UserRound,
} from "@compozy/ui/icons";

import {
  Button,
  CommandItem,
  Filters,
  FiltersWithSearch,
  Icon,
  type FilterFieldConfig,
} from "@compozy/ui";

import {
  AgentIdentityLabel,
  AgentIdentityMark,
} from "@/systems/agent/components/agent-identity-mark";

import { PaletteGroup } from "./groups";
import { lineRowClass } from "./rows";
import { AGENT_NAMES, PROJECT_NAMES, type FilterSuggestion, type SearchChip } from "./filter-words";
import { contains } from "./text";

const IS = [{ value: "is", label: "is" }];
const base = { operators: IS, defaultOperator: "is" } as const;

/** A value nobody has keeps its chip, with a warning mark. */
const projectValue: FilterFieldConfig<string>["customValueRenderer"] = values => {
  const [value = ""] = values;
  const known = PROJECT_NAMES.some(name => contains(name, value));
  return (
    <span className="flex items-center gap-1.5">
      {known ? null : <TriangleAlert aria-hidden="true" className="size-3.5 text-warning" />}
      {value || "Choose…"}
    </span>
  );
};

const FIELDS: FilterFieldConfig<string>[] = [
  {
    ...base,
    key: "from",
    label: "Written by",
    icon: <Icon as={MessageSquare} size="sm" />,
    type: "select",
    options: [
      { value: "me", label: "Me" },
      { value: "agent", label: "An agent" },
    ],
  },
  {
    ...base,
    key: "project",
    label: "Project",
    icon: <Icon as={FolderGit2} size="sm" />,
    type: "select",
    searchable: true,
    options: PROJECT_NAMES.map(name => ({ value: name, label: name })),
    customValueRenderer: projectValue,
  },
  {
    ...base,
    key: "agent",
    label: "Agent",
    icon: <Icon as={UserRound} size="sm" />,
    type: "select",
    searchable: true,
    options: AGENT_NAMES.map(name => ({
      value: name,
      label: name,
      icon: <AgentIdentityMark aria-hidden="true" name={name} quietIdle size={16} />,
    })),
  },
  {
    ...base,
    key: "when",
    label: "Date",
    icon: <Icon as={Clock} size="sm" />,
    type: "select",
    options: [
      { value: "after:1d", label: "Last 24 hours" },
      { value: "after:7d", label: "Last 7 days" },
      { value: "after:30d", label: "Last 30 days" },
      { value: "before:30d", label: "Older than 30 days" },
    ],
  },
  {
    ...base,
    key: "is",
    label: "Shelf",
    icon: <Icon as={Archive} size="sm" />,
    type: "select",
    options: [
      { value: "active", label: "Active" },
      { value: "later", label: "Later" },
      { value: "archived", label: "Archived" },
    ],
  },
  {
    ...base,
    key: "file",
    label: "File",
    icon: <Icon as={FileText} size="sm" />,
    type: "text",
    placeholder: "tokens.css",
  },
  {
    ...base,
    key: "cmd",
    label: "Command",
    icon: <Icon as={SquareTerminal} size="sm" />,
    type: "text",
    placeholder: "make gate",
  },
];

interface SearchFilterProps {
  chips: readonly SearchChip[];
  onChange: (chips: SearchChip[]) => void;
}

export function SearchFilterButton({ chips, onChange }: SearchFilterProps) {
  return (
    <FiltersWithSearch<string>
      allowMultiple={false}
      className="shrink-0"
      fields={FIELDS}
      filters={[...chips]}
      menuPopupClassName="w-60"
      onChange={onChange}
      showChips={false}
      size="sm"
      trigger={
        <Button className="gap-1.5 text-fg-2" size="sm" type="button" variant="quiet">
          <Icon as={ListFilter} size="sm" />
          Filter
        </Button>
      }
    />
  );
}

export function SearchFilterChips({ chips, onChange }: SearchFilterProps) {
  if (chips.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-2 px-5 pb-4" data-testid="search-filters">
      <Filters<string>
        allowMultiple={false}
        className="contents"
        fields={FIELDS}
        filters={[...chips]}
        onChange={onChange}
        showMenu={false}
        size="sm"
      />
      <Button
        className="text-subtle"
        onClick={() => onChange([])}
        size="sm"
        type="button"
        variant="quiet"
      >
        Clear
      </Button>
    </div>
  );
}

const HEADINGS = {
  project: "Only in this project",
  agent: "Only this agent",
  from: "Only messages written by",
  is: "Only on this shelf",
} as const;

export function FilterSuggestionGroup({
  suggestions,
  countOf,
  onPick,
}: {
  suggestions: readonly FilterSuggestion[];
  /** How many sessions stay with this value. */
  countOf: (suggestion: FilterSuggestion) => number;
  onPick: (suggestion: FilterSuggestion) => void;
}) {
  const [first] = suggestions;
  if (!first) return null;
  return (
    <PaletteGroup heading={HEADINGS[first.key]}>
      {suggestions.map(suggestion => (
        <CommandItem
          className={lineRowClass}
          forceMount
          key={suggestion.value}
          onSelect={() => onPick(suggestion)}
          value={`suggest:${suggestion.value}`}
        >
          {suggestion.key === "agent" ? (
            <AgentIdentityMark aria-hidden="true" name={suggestion.value} quietIdle size={20} />
          ) : null}
          {suggestion.key === "project" ? (
            <span className="grid size-5 shrink-0 place-items-center">
              <Folder className="size-4 text-subtle" />
            </span>
          ) : null}
          <span className="min-w-0 truncate leading-5">
            {suggestion.key === "agent" ? (
              <AgentIdentityLabel name={suggestion.value} />
            ) : (
              suggestion.value
            )}
          </span>
          <span className="ms-auto text-eyebrow text-subtle tabular-nums">
            {countOf(suggestion)}
          </span>
        </CommandItem>
      ))}
    </PaletteGroup>
  );
}
