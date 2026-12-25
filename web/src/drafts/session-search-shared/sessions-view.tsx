/**
 * The palette's Sessions view: the sessions at the left, the conversation of the selected one at
 * the right. The frame keeps one size, so nothing moves while the operator types.
 */
import { ArrowLeft, SearchX } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  cn,
  Command,
  CommandDialog,
  CommandInput,
  CommandList,
  Empty,
  Icon,
  Pill,
} from "@compozy/ui";

import { OsPaletteFooter } from "@/systems/os/components/os-palette-footer";

import { goToDraft } from "../swarm-shared/go-to-state";
import { FilterSuggestionGroup, SearchFilterButton, SearchFilterChips } from "./filters";
import { SessionResultGroups } from "./groups";
import {
  STATE_FILTERS,
  useSessionsView,
  type SessionsViewModel,
  type SessionsViewPreset,
} from "./hooks/use-sessions-view";
import { SessionSearchNote } from "./notes";
import { SessionSearchPreview } from "./preview";
import type { IndexState } from "./types";

/** The states the results have. One state alone gives nothing to choose. */
function StateFilterRow({ view }: { view: SessionsViewModel }) {
  const states = STATE_FILTERS.filter(filter => filter.id === "all" || view.counts(filter.id) > 0);
  if (states.length < 3) return null;
  return (
    <div aria-label="Session state" className="flex flex-wrap gap-1 px-2 pt-3 pb-1" role="group">
      {states.map(filter => {
        const active = filter.id === view.state;
        return (
          <Pill
            active={active}
            aria-pressed={active}
            className={cn("text-small-body", active ? "text-fg" : "bg-transparent text-subtle")}
            key={filter.id}
            onClick={() => view.setState(filter.id)}
            render={<button type="button" />}
            size="md"
            tone="neutral"
          >
            {filter.label}
            <span className="text-subtle tabular-nums">{view.counts(filter.id)}</span>
          </Pill>
        );
      })}
    </div>
  );
}

function NoResults({ view }: { view: SessionsViewModel }) {
  const { unknown } = view;
  return (
    <Empty
      action={
        view.chips.length > 0 ? (
          <Button onClick={() => view.setChips([])} size="sm" type="button" variant="outline">
            Clear filters
          </Button>
        ) : undefined
      }
      className="pb-16"
      icon={SearchX}
      title={
        unknown
          ? `No ${unknown.key} named “${unknown.value}”`
          : `No sessions match “${view.text.trim() || view.query}”`
      }
    />
  );
}

export interface SessionsViewPaletteProps extends SessionsViewPreset {
  index?: IndexState;
  /** The selected message was removed after the search. */
  gone?: boolean;
}

export function SessionsViewPalette({
  index = "ready",
  gone = false,
  ...preset
}: SessionsViewPaletteProps) {
  const [open, setOpen] = useState(true);
  const view = useSessionsView(preset);
  const none = view.results === 0 && !view.suggesting;
  return (
    <CommandDialog
      className="top-[7dvh] shell-wide:top-[14dvh] sm:max-w-[min(var(--width-modal-xl),calc(100vw-4rem))]"
      onOpenChange={setOpen}
      open={open}
      title="Sessions"
    >
      <Command
        className="@container/palette h-[min(var(--height-modal-md),82dvh)] min-w-0 p-0"
        onKeyDownCapture={view.onKeyDown}
        onPointerMoveCapture={view.onPointerMove}
        onValueChange={view.select}
        shouldFilter={false}
        value={view.selected}
      >
        <div className="shrink-0 border-b border-line">
          <div className="flex h-16 items-center gap-1 ps-3 pe-4">
            <Button
              aria-label="Back to commands"
              onClick={() => goToDraft("session-search-01-palette", "results")}
              size="icon-sm"
              type="button"
              variant="quiet"
            >
              <Icon as={ArrowLeft} />
            </Button>
            <div className="min-w-0 flex-1 [&_[data-slot=command-input-group]]:h-12 [&_[data-slot=command-input-group]]:gap-3 [&_[data-slot=command-input-group]]:text-prose-h2">
              <CommandInput
                autoFocus
                onValueChange={view.change}
                placeholder="Search titles and messages…"
                value={view.text}
                variant="quiet"
              />
            </div>
            <SearchFilterButton chips={view.chips} onChange={view.setChips} />
          </div>
          <SearchFilterChips chips={view.chips} onChange={view.setChips} />
        </div>
        {none ? (
          <div className="min-h-0 flex-1">
            <NoResults view={view} />
          </div>
        ) : (
          <div className="flex min-h-0 flex-1">
            <div className="flex min-w-0 flex-1 flex-col @4xl/palette:w-104 @4xl/palette:flex-none">
              {view.suggesting ? null : <StateFilterRow view={view} />}
              <CommandList className="max-h-none min-h-0 flex-1 scroll-py-3 px-2 py-3">
                {view.suggesting ? (
                  <FilterSuggestionGroup
                    countOf={view.countOf}
                    onPick={view.accept}
                    suggestions={view.suggestions}
                  />
                ) : (
                  <SessionResultGroups answer={view.answer} onOpen={view.open} project />
                )}
              </CommandList>
              {view.searching ? (
                <SessionSearchNote className="border-t border-line px-5 py-3" index={index} />
              ) : null}
            </div>
            <div className="hidden min-w-0 flex-1 border-s border-line bg-canvas @4xl/palette:block">
              {view.entry ? (
                <SessionSearchPreview
                  entry={view.entry}
                  gone={gone}
                  key={view.entry.session.id}
                  onStep={view.step}
                  query={view.query}
                  sequence={view.sequence}
                  target={view.answer.targets.find(
                    hit => hit.session.id === view.entry?.session.id
                  )}
                />
              ) : (
                <Empty icon={SearchX} title="No sessions match here" />
              )}
            </div>
          </div>
        )}
        <OsPaletteFooter
          backHint={view.searching ? undefined : "back"}
          className="shrink-0 border-line px-5 py-3"
          enterHint={view.suggesting ? "use filter" : "open"}
          hasFilters={!view.suggesting}
          nextHint={view.steps && !view.suggesting ? "next match" : undefined}
        />
      </Command>
    </CommandDialog>
  );
}
