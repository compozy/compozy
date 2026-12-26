import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/shell";
import type { RefObject } from "react";

import { Command, CommandEmpty, CommandInput, CommandList } from "@compozy/ui";
import { FileText, Globe } from "@compozy/ui/icons";

import { useMediaQuery } from "@/hooks/use-media-query";
import { cn } from "@/lib/utils";
import { fileSearchText, SessionSearchNote } from "@/systems/session/components/session-search";

import {
  PALETTE_SEARCH_ALL_PROJECTS_VALUE,
  PALETTE_SESSIONS_THAT_USED_VALUE,
  PALETTE_SHOW_ALL_RESULTS_VALUE,
} from "../hooks/os-palette-selection-values";
import type { OsPaletteRootModel } from "../hooks/use-os-palette-root";
import {
  paletteFieldClass,
  paletteFrameFooterClass,
  paletteFrameListClass,
  paletteFrameNoteClass,
} from "../lib/palette-view-inset";
import { acceptGhostCompletion } from "../lib/ranking/ghost";
import { OsPaletteActionRow } from "./os-palette-action-row";
import { OsPaletteDomainSections } from "./os-palette-domain-sections";
import { OsPaletteEntitySections } from "./os-palette-entity-sections";
import { OsPaletteFooter } from "./os-palette-footer";
import { OsPaletteResultCount } from "./os-palette-result-count";
import { OsPaletteResults } from "./os-palette-results";

export interface OsPaletteRootFrameProps {
  model: OsPaletteRootModel;
  /** The highlighted row value, resolved against the live list. */
  selected: string;
  values: readonly string[];
  contentRef: RefObject<HTMLDivElement | null>;
  /** Command ids the daemon is currently running for this client. */
  pending: ReadonlySet<string>;
  onSelectionChange: (value: string) => void;
}

/** Rows that act on the text itself. They never count as a result. */
function isSearchAction(model: OsPaletteRootModel, value: string): boolean {
  return (
    value === PALETTE_SHOW_ALL_RESULTS_VALUE ||
    value === PALETTE_SESSIONS_THAT_USED_VALUE ||
    value === PALETTE_SEARCH_ALL_PROJECTS_VALUE ||
    value === model.fallback?.value
  );
}

/** Rows at the end of the list, after every group. */
function isLastAction(value: string): boolean {
  return value === PALETTE_SESSIONS_THAT_USED_VALUE || value === PALETTE_SEARCH_ALL_PROJECTS_VALUE;
}

/** Copy, hints, and the empty state the root frame derives from the live model. */
function rootFrameView(
  model: OsPaletteRootModel,
  selected: string,
  values: readonly string[],
  locale: Locale = getLocale()
) {
  const domainLoading = model.domainSections.some(section => section.loading);
  const domainFailed = model.domainSections.some(section => section.error !== null);
  const found = values.some(value => !isSearchAction(model, value));
  const search = model.destination ? undefined : model.entities.sessionSearch;
  const noMatch = !found && !domainLoading && search?.settled === true && search.total === 0;
  const pending = domainLoading || search?.pending === true;
  const empty = values.length === 0 && !noMatch && !pending;
  // The actions hint is only true while there is a row to act on, and its chord
  // comes from the keymap the daemon serves.
  const paletteToggleChords = model.registry.byId.get("palette.open")?.chords ?? [];
  const actionsChord =
    !found ||
    model.destination ||
    isSearchAction(model, selected) ||
    paletteToggleChords.length === 0
      ? undefined
      : paletteToggleChords.join(" / ");
  return {
    empty,
    found,
    noMatch,
    /** The move and open keys act on a row, or on one that is on its way. */
    hasTargets: values.length > 0 || pending,
    /** These rows follow the one that shows all results, without a space between them. */
    joinsShowAll:
      values.filter(value => !isLastAction(value)).at(-1) === PALETTE_SHOW_ALL_RESULTS_VALUE &&
      !domainLoading &&
      !domainFailed,
    actionsChord,
    emptyCopy: rootEmptyCopy(model, locale),
    placeholder: !model.destination
      ? m.shell_search_apps_sessions_messages_and_actions({}, { locale })
      : model.destinationWindowId === null
        ? m.shell_open_on_this_desktop({}, { locale })
        : m.shell_open_in_this_tab({}, { locale }),
    enterHint: model.destination ? m.shell_open_here({}, { locale }) : m.shell_open({}, { locale }),
  };
}

function rootEmptyCopy(model: OsPaletteRootModel, locale: Locale = getLocale()): string {
  if (model.destinationEmpty) return m.shell_nothing_can_open_in_this_tab_yet({}, { locale });
  return model.destination
    ? m.shell_no_matches_try_an_app_or_a_session({}, { locale })
    : m.shell_no_matches_try_an_app_a_session_title({}, { locale });
}

/** The rows that send the same text to another search. */
function LastActions({ model, spaced }: { model: OsPaletteRootModel; spaced: boolean }) {
  const locale = useLocale();
  const { searchedFile } = model;
  if (searchedFile === null && !model.canSearchAllProjects) return null;
  return (
    <div className={spaced ? "mt-3" : undefined}>
      {searchedFile === null ? null : (
        <OsPaletteActionRow
          end={<span className="font-mono text-mono-id">{fileSearchText(searchedFile)}</span>}
          icon={<FileText className="size-4" />}
          onSelect={() => model.showSessionsThatUsed(searchedFile)}
          value={PALETTE_SESSIONS_THAT_USED_VALUE}
        >
          {m.shell_sessions_that_used({ file: searchedFile }, { locale })}
        </OsPaletteActionRow>
      )}
      {model.canSearchAllProjects ? (
        <OsPaletteActionRow
          icon={<Globe className="size-4" />}
          onSelect={model.searchAllProjects}
          value={PALETTE_SEARCH_ALL_PROJECTS_VALUE}
        >
          {m.shell_search_all_projects({}, { locale })}
        </OsPaletteActionRow>
      ) : null}
    </div>
  );
}

/**
 * The palette at rest: query, results, footer.
 *
 * cmdk filters nothing (`shouldFilter={false}`): the projection decides
 * membership and order, and `resolveCommandSelection` keeps the highlight steady
 * while a live catalog churns underneath it — which is also what makes the
 * action panel's nearest-neighbour fallback work when its row disappears.
 */
export function OsPaletteRootFrame({
  model,
  selected,
  values,
  contentRef,
  pending,
  onSelectionChange,
}: OsPaletteRootFrameProps) {
  const locale = useLocale();

  const compact = useMediaQuery("(max-width: 30rem)");
  const view = rootFrameView(model, selected, values, locale);
  const search = model.destination ? undefined : model.entities.sessionSearch;
  return (
    <Command
      className="max-h-[82dvh] p-0"
      data-destination={model.destination ? "" : undefined}
      data-stale={model.registry.stale ? "" : undefined}
      data-testid="os-command-palette"
      ref={contentRef}
      shouldFilter={false}
      value={selected}
      onValueChange={onSelectionChange}
    >
      <div
        className={cn(
          "relative flex h-16 shrink-0 items-center border-b border-line px-3 [&>*]:flex-1",
          paletteFieldClass
        )}
      >
        <CommandInput
          variant="quiet"
          autoFocus
          placeholder={
            compact && !model.destination ? m.shell_search({}, { locale }) : view.placeholder
          }
          value={model.query}
          onKeyDown={event => {
            if (event.key !== "ArrowRight") return;
            const accepted = acceptGhostCompletion(
              model.query,
              model.ghostTail,
              event.currentTarget.selectionStart,
              event.currentTarget.selectionEnd
            );
            if (accepted === null) return;
            event.preventDefault();
            model.setQuery(accepted);
          }}
          onValueChange={model.setQuery}
        />
        {model.ghostTail === null ? null : (
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-y-0 start-13.5 end-6.5 flex items-center overflow-hidden text-prose-h2"
            data-testid="os-palette-ghost"
          >
            <span className="invisible whitespace-pre">{model.query}</span>
            <span className="whitespace-pre text-faint">{model.ghostTail}</span>
          </div>
        )}
      </div>
      <CommandList className={paletteFrameListClass}>
        {view.empty ? (
          <CommandEmpty className="px-4 py-8 text-pretty" data-testid="os-palette-empty">
            {view.emptyCopy}
          </CommandEmpty>
        ) : null}
        {view.noMatch ? (
          <p
            className="px-3 pt-2 pb-3 text-item-title text-subtle"
            data-testid="os-palette-empty"
            role="status"
          >
            {m.shell_no_sessions_match({ query: model.query.trim() }, { locale })}
          </p>
        ) : null}
        <OsPaletteResults
          fallback={model.fallback}
          fallbackPending={model.fallbackPending}
          pending={pending}
          searching={search !== undefined}
          sections={model.sections}
          onSelect={model.runCommand}
          onSelectFallback={model.runFallback}
        />
        <OsPaletteEntitySections
          destination={model.destination}
          entities={model.entities}
          onGoToTab={model.goToTab}
          onLinkSession={model.linkSession}
          onMoveSession={model.moveSession}
          onMoveToComputer={model.moveToComputer}
          onNewSessionSameSetup={model.newSessionSameSetup}
          onOpenSession={model.openSession}
          onRewindSession={model.rewindSession}
          onSelectWorktree={model.selectWorktree}
          onShowAllResults={model.showAllResults}
        />
        <OsPaletteDomainSections
          onOpen={model.openDomainRow}
          searching={search !== undefined}
          sections={model.domainSections}
        />
        <LastActions model={model} spaced={view.found && !view.joinsShowAll} />
      </CommandList>
      {search === undefined ? null : (
        <SessionSearchNote
          className={paletteFrameNoteClass}
          filterProblems={search.filterProblems}
          incompleteComputers={search.incompleteComputers}
          index={search.index}
          olderComputers={search.olderComputers}
          truncated={search.truncated}
        />
      )}
      <OsPaletteResultCount
        count={search?.settled ? search.total : null}
        truncated={search?.truncated}
      />
      <OsPaletteFooter
        className={paletteFrameFooterClass}
        {...(view.actionsChord === undefined ? {} : { actionsChord: view.actionsChord })}
        canMove={view.hasTargets}
        enterHint={view.hasTargets ? view.enterHint : undefined}
      />
    </Command>
  );
}
