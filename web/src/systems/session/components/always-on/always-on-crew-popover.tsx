import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import {
  Button,
  cn,
  Eyebrow,
  Item,
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
  SearchInput,
  type AgentAvatarState,
} from "@compozy/ui";

import type { ComputerId } from "@/lib/computer-scope";
import { AgentMark } from "@/systems/agent/components/agent-mark";
import {
  agentAvatarAppearance,
  agentInstanceAvatarState,
  agentInstancesByUrgency,
  InlineCodeText,
  type AgentInstancePayload,
} from "@/systems/agent";

import { useResumeAll } from "../../hooks/use-resume-all";

interface Band {
  id: string;
  states: readonly AgentAvatarState[];
  label: (locale: Locale) => string;
  count: (count: string, locale: Locale) => string;
}

const BANDS: readonly Band[] = [
  {
    id: "needs-you",
    states: ["needs-you", "failed"],
    label: locale => m.session_sidebar_always_on_crew_needs_you({}, { locale }),
    count: (count, locale) =>
      m.session_sidebar_always_on_crew_count_needs_you({ count }, { locale }),
  },
  {
    id: "working",
    states: ["working", "starting"],
    label: locale => m.session_sidebar_always_on_crew_working({}, { locale }),
    count: (count, locale) => m.session_sidebar_always_on_crew_count_working({ count }, { locale }),
  },
  {
    id: "resting",
    states: ["idle", "unknown"],
    label: locale => m.session_sidebar_always_on_crew_resting({}, { locale }),
    count: (count, locale) => m.session_sidebar_always_on_crew_count_resting({ count }, { locale }),
  },
  {
    id: "paused",
    states: ["paused"],
    label: locale => m.session_sidebar_always_on_crew_paused({}, { locale }),
    count: (count, locale) => m.session_sidebar_always_on_crew_count_paused({ count }, { locale }),
  },
];

const SEARCH_FROM = 7;

function summary(instances: readonly AgentInstancePayload[], locale: Locale) {
  return BANDS.flatMap(band => {
    const count = instances.filter(instance =>
      band.states.includes(agentInstanceAvatarState(instance))
    ).length;
    return count > 0 ? [band.count(count.toLocaleString(locale), locale)] : [];
  }).join(" · ");
}

/** "N agents in scope", singular or plural by the locale's rules. */
function crewCopy(kind: "show_all" | "title", total: number, scope: string, locale: Locale) {
  const count = total.toLocaleString(locale);
  const one = new Intl.PluralRules(locale).select(total) === "one";
  if (kind === "title") {
    return one
      ? m.session_sidebar_always_on_crew_title_one({ count, scope }, { locale })
      : m.session_sidebar_always_on_crew_title_other({ count, scope }, { locale });
  }
  return one
    ? m.session_sidebar_always_on_crew_show_all_one({ count, scope }, { locale })
    : m.session_sidebar_always_on_crew_show_all_other({ count, scope }, { locale });
}

function CrewRow({
  instance,
  current,
  onOpen,
}: {
  instance: AgentInstancePayload;
  current: boolean;
  onOpen: (instance: AgentInstancePayload) => void;
}) {
  return (
    <Item
      aria-current={current ? "page" : undefined}
      as="button"
      // Navigation, not a toggle: aria-current and the selected plate, without Item's aria-pressed.
      className={cn("w-full gap-3 px-2 py-1.5 text-left", current && "bg-selected")}
      onClick={() => onOpen(instance)}
    >
      <AgentMark
        appearance={agentAvatarAppearance(instance.resolved_appearance, instance.agent_name)}
        label={instance.label}
        provider={instance.provider}
        quietIdle
        size={32}
        state={agentInstanceAvatarState(instance)}
        surfaceClassName="ring-popover"
      />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate text-body font-medium text-fg">{instance.label}</span>
        {instance.now ? (
          <span className="truncate text-small-body text-muted-foreground">{instance.now}</span>
        ) : null}
      </span>
    </Item>
  );
}

/** The whole crew of a scope, for when the row runs out of room. */
export function AlwaysOnCrewPopover({
  instances,
  hidden,
  computerId,
  canManage = true,
  currentId,
  currentInside,
  scopeName,
  onOpen,
}: {
  /** Everyone in the row: the popover shows the whole crew, not only the overflow. */
  instances: readonly AgentInstancePayload[];
  /** How many the row couldn't fit, for the trigger's `+N`. */
  hidden: number;
  computerId?: ComputerId;
  canManage?: boolean;
  /** The agent whose session is open, marked in the crew. */
  currentId?: string;
  /** The open agent sits past the row's seats, so `+N` stands in for its seat. */
  currentInside?: boolean;
  scopeName: string;
  onOpen: (instance: AgentInstancePayload) => void;
}) {
  const locale = useLocale();
  const [query, setQuery] = useState("");
  const resumeAll = useResumeAll(instances, computerId);
  const needle = query.trim().toLowerCase();
  const shown = agentInstancesByUrgency(instances).filter(instance =>
    instance.label.toLowerCase().includes(needle)
  );
  return (
    <Popover>
      <PopoverTrigger
        aria-label={crewCopy("show_all", instances.length, scopeName, locale)}
        className={cn(
          "grid size-9 shrink-0 place-items-center rounded-full bg-surface-2 text-small-body font-medium text-muted-foreground tabular-nums outline-none hover:bg-hover hover:text-fg focus-visible:shadow-focus-ring",
          currentInside && "bg-selected text-fg hover:bg-selected"
        )}
        data-current={currentInside ? "true" : undefined}
        data-testid="always-on-crew"
      >
        +{hidden}
      </PopoverTrigger>
      <PopoverContent
        align="start"
        className="flex max-h-[var(--available-height)] w-96 max-w-[calc(100dvw-2rem)] flex-col gap-3 overflow-y-auto p-3 wrap-anywhere"
      >
        <div className="flex items-start gap-3 px-1 pt-1">
          <div className="flex min-w-0 flex-1 flex-col gap-0.5">
            {/* Names the dialog: the title's id is the popup's `aria-labelledby`. */}
            <PopoverTitle className="text-heading font-medium text-fg-strong">
              {crewCopy("title", instances.length, scopeName, locale)}
            </PopoverTitle>
            <span className="text-small-body text-muted-foreground">
              {summary(instances, locale)}
            </span>
          </div>
          {canManage && resumeAll.offered ? (
            <Button
              disabled={resumeAll.pending}
              onClick={resumeAll.run}
              size="sm"
              type="button"
              variant="secondary"
            >
              {resumeAll.pending
                ? m.session_sidebar_always_on_crew_resuming({}, { locale })
                : m.session_sidebar_always_on_crew_resume_all({}, { locale })}
            </Button>
          ) : null}
        </div>
        {resumeAll.error ? (
          <p className="px-1 text-small-body text-destructive" role="alert">
            <InlineCodeText text={resumeAll.error} />
          </p>
        ) : null}
        {instances.length >= SEARCH_FROM ? (
          <SearchInput
            aria-label={m.session_sidebar_always_on_crew_find({}, { locale })}
            containerClassName="min-w-0"
            onChange={setQuery}
            placeholder={m.session_sidebar_always_on_crew_find_placeholder({}, { locale })}
            value={query}
          />
        ) : null}
        <div className="flex max-h-96 min-h-16 flex-col gap-3 overflow-y-auto overscroll-contain">
          {BANDS.map(band => {
            const members = shown.filter(instance =>
              band.states.includes(agentInstanceAvatarState(instance))
            );
            if (members.length === 0) return null;
            return (
              <div className="flex flex-col gap-0.5" key={band.id}>
                <Eyebrow className="px-2 pb-1 text-subtle">{band.label(locale)}</Eyebrow>
                {members.map(instance => (
                  <CrewRow
                    current={instance.id === currentId}
                    instance={instance}
                    key={instance.id}
                    onOpen={onOpen}
                  />
                ))}
              </div>
            );
          })}
          {shown.length === 0 ? (
            <p className="px-2 py-3 text-small-body text-muted-foreground">
              {m.session_sidebar_always_on_crew_no_match({}, { locale })}
            </p>
          ) : null}
        </div>
      </PopoverContent>
    </Popover>
  );
}
