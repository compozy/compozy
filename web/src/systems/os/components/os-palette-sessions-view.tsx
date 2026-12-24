import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { Empty } from "@compozy/ui";
import { SearchX } from "@compozy/ui/icons";

import {
  searchedWords,
  SessionSearchFilterButton,
  SessionSearchFilterChips,
  SessionSearchPreview,
} from "@/systems/session";

import { useOsPaletteSessionsField } from "../hooks/use-os-palette-sessions-field";
import { useOsPaletteSessionsKeys } from "../hooks/use-os-palette-sessions-keys";
import {
  useOsPaletteSessionsPreview,
  type OsPaletteSessionsPreview,
} from "../hooks/use-os-palette-sessions-preview";
import {
  useOsPaletteSessionsView,
  type OsPaletteSessionsViewModel,
} from "../hooks/use-os-palette-sessions-view";
import { useOsPaletteViewFrame } from "../hooks/use-os-palette-view-frame";
import type { PaletteFilterSuggestion } from "../lib/palette-sessions-search";
import type { PaletteViewDefinition } from "../lib/palette-view-registry";
import type { PaletteBreadcrumb, PaletteViewSearch } from "../lib/palette-view-stack";
import { OsPaletteWideView } from "./os-palette-wide-view";

export interface OsPaletteSessionsViewProps {
  definition: PaletteViewDefinition;
  breadcrumb: PaletteBreadcrumb;
  /** The search that the view continues. */
  initialSearch: PaletteViewSearch;
  onPop: () => void;
  onDismiss: () => void;
}

/** The second column: the conversation, or what a filter value leaves when that is nothing. */
function SessionsAside({
  shown,
  suggestion,
  placeOf,
}: Pick<OsPaletteSessionsPreview, "shown"> &
  Pick<OsPaletteSessionsViewModel, "placeOf"> & {
    suggestion: PaletteFilterSuggestion | undefined;
  }) {
  const locale = useLocale();
  if (shown) {
    return (
      <SessionSearchPreview
        key={shown.preview.value}
        place={placeOf(shown.result)}
        preview={shown.preview}
        result={shown.result.view}
      />
    );
  }
  if (suggestion?.found?.count !== 0) return null;
  return (
    <Empty
      className="h-full pb-16"
      icon={SearchX}
      title={m.shell_no_sessions_match({ query: searchedWords(suggestion.text) }, { locale })}
    />
  );
}

/**
 * The sessions of the palette: the results, and the conversation of the selected one beside them.
 * The keyboard stays in the field.
 */
export function OsPaletteSessionsView({
  definition,
  breadcrumb,
  initialSearch,
  onPop,
  onDismiss,
}: OsPaletteSessionsViewProps) {
  const locale = useLocale();
  const field = useOsPaletteSessionsField(initialSearch);
  const view = useOsPaletteSessionsView({ field, onDismiss });
  const { content, filters, suggestions } = view;
  const { frameRef, inputRef, selected, setSelected } = useOsPaletteViewFrame(content, field.query);
  const { rows, shown, steps } = useOsPaletteSessionsPreview(view, selected);
  const suggestion = suggestions.find(({ value }) => value === selected);
  const suggesting = suggestions.length > 0;
  const onInputKeyDown = useOsPaletteSessionsKeys({
    steps,
    accept: suggestion && (() => field.accept(suggestion.option)),
    onEmptyBackspace: () => field.dropChip() || content.onEmptyQueryBackspace(),
    onPop,
  });

  return (
    <OsPaletteWideView
      backHint={field.text === "" && field.chips.length === 0 ? content.backHint : undefined}
      backLabel={
        breadcrumb.visible.length > 1
          ? m.shell_back({}, { locale })
          : m.shell_back_to_commands({}, { locale })
      }
      content={{
        ...content,
        aside: <SessionsAside placeOf={view.placeOf} shown={shown} suggestion={suggestion} />,
        rows,
      }}
      definition={definition}
      enterHint={suggesting ? m.shell_use_filter({}, { locale }) : undefined}
      fieldEnd={<SessionSearchFilterButton {...filters} />}
      filters={<SessionSearchFilterChips {...filters} />}
      frameRef={frameRef}
      hasFilters={!suggesting}
      inputRef={inputRef}
      nextHint={steps?.next ? m.shell_next_match({}, { locale }) : undefined}
      query={field.text}
      selected={selected}
      onInputKeyDown={onInputKeyDown}
      onPop={onPop}
      onQueryChange={field.change}
      onSelectionChange={setSelected}
    />
  );
}
