import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { Button } from "@compozy/ui";

import { useCmdPaletteDeclarativeView } from "../hooks/use-cmd-palette-declarative-view";
import { useCmdPaletteProgramView } from "../hooks/use-cmd-palette-program-view";
import type { CmdPaletteDispatch } from "../hooks/use-cmd-palette-dispatch";
import { useOsPaletteDomainView } from "../hooks/use-os-palette-domain-view";
import { useOsPaletteSessionsView } from "../hooks/use-os-palette-sessions-view";
import { OS_APP_DESCRIPTORS } from "../lib/app-catalog";
import {
  parseExtensionName,
  paletteViewDefinition,
  type PaletteViewId,
} from "../lib/palette-view-registry";
import type { PaletteBreadcrumb, PaletteViewSearch } from "../lib/palette-view-stack";
import type { WindowManagerRegisteredClientView } from "../lib/window-manager-types";
import { useProfilesPaletteView } from "@/systems/profiles";

import { OsPaletteViewShell } from "./os-palette-view-shell";
import type { OsPaletteDomainRow } from "../lib/os-palette-domain-search";

interface PaletteViewFrameProps {
  dispatch: CmdPaletteDispatch;
  breadcrumb: PaletteBreadcrumb;
  query: string;
  searchAllProjects: boolean;
  onQueryChange: (query: string) => void;
  onPop: () => void;
  onDismiss: () => void;
  client: WindowManagerRegisteredClientView | null;
}

/**
 * One registration = one frame: it names the view's controller and hands its
 * content to the shared shell. Everything visible and every keystroke belong to
 * the shell, so a second view is this file plus a controller — not a second
 * palette.
 */
function SessionsPaletteViewFrame({
  client: _client,
  dispatch: _dispatch,
  onDismiss,
  searchAllProjects,
  ...shell
}: PaletteViewFrameProps) {
  const locale = useLocale();
  const content = useOsPaletteSessionsView({ query: shell.query, searchAllProjects, onDismiss });
  const definition = paletteViewDefinition("sessions", locale);
  if (definition === null) return null;
  return <OsPaletteViewShell definition={definition} content={content} {...shell} />;
}

/**
 * Profiles renders identities, not catalog entries, so it names its own
 * controller. Switching happens inline; every mutation hands off to the shared
 * lifecycle dialogs, which is why nothing here touches a plan.
 */
function ProfilesPaletteViewFrame({
  client: _client,
  dispatch: _dispatch,
  onDismiss,
  searchAllProjects: _searchAllProjects,
  ...shell
}: PaletteViewFrameProps) {
  const locale = useLocale();
  const content = useProfilesPaletteView({ query: shell.query, onDismiss });
  const definition = paletteViewDefinition("profiles", locale);
  if (definition === null) return null;
  return <OsPaletteViewShell definition={definition} content={content} {...shell} />;
}

function DomainPaletteViewFrame({
  client: _client,
  dispatch: _dispatch,
  onDismiss,
  openDomainRow,
  searchAllProjects: _searchAllProjects,
  viewId,
  ...shell
}: PaletteViewFrameProps & { viewId: string; openDomainRow: (row: OsPaletteDomainRow) => void }) {
  const locale = useLocale();

  const definition = paletteViewDefinition(viewId, locale);
  const fallbackDefinition = definition ?? unavailableDefinition(viewId, locale);
  const content = useOsPaletteDomainView(fallbackDefinition, {
    query: shell.query,
    onDismiss,
    openDomainRow,
  });
  return <OsPaletteViewShell definition={fallbackDefinition} content={content} {...shell} />;
}

function DeclarativePaletteViewFrame({
  client,
  dispatch,
  onDismiss,
  searchAllProjects: _searchAllProjects,
  viewId,
  ...shell
}: PaletteViewFrameProps & { viewId: string }) {
  const locale = useLocale();
  const program = useCmdPaletteProgramView({
    client,
    dispatch,
    onDismiss,
    onQueryChange: shell.onQueryChange,
    query: shell.query,
    viewId,
  });
  const declarative = useCmdPaletteDeclarativeView({
    dispatch,
    enabled: program.declarative,
    onDismiss,
    query: shell.query,
    viewId,
  });
  const model = program.declarative ? declarative : program;
  if (program.declarative && (model.timedOut || model.error)) {
    const source = parseExtensionName(viewId);
    return (
      <OsPaletteViewShell
        definition={model.definition}
        content={{
          kind: "list",
          rows: [],
          header: null,
          empty: (
            <div className="space-y-3 px-4 py-8 text-center text-pretty wrap-anywhere text-small-body text-muted-foreground">
              <p>
                {source
                  ? m.shell_view_unavailable({ source }, { locale })
                  : m.shell_view_unavailable_2({}, { locale })}
              </p>
              <Button size="sm" variant="secondary" onClick={model.retry}>
                {m.shell_retry({}, { locale })}
              </Button>
            </div>
          ),
          note: null,
          backHint: m.shell_back({}, { locale }),
          resetKey: `${viewId}:unavailable`,
          onEmptyQueryBackspace: () => false,
        }}
        loading={model.loading}
        {...shell}
      />
    );
  }
  return (
    <OsPaletteViewShell
      definition={model.definition}
      content={model.content}
      loading={model.loading}
      {...shell}
    />
  );
}

export interface OsPaletteViewStackProps {
  client: WindowManagerRegisteredClientView | null;
  dispatch: CmdPaletteDispatch;
  viewId: PaletteViewId;
  /** The search that the view continues. Absent, the field starts empty. */
  initialSearch?: PaletteViewSearch;
  breadcrumb: PaletteBreadcrumb;
  onPop: () => void;
  onDismiss: () => void;
  openDomainRow: (row: OsPaletteDomainRow) => void;
}

const EMPTY_SEARCH: PaletteViewSearch = { query: "", searchAllProjects: false };

/**
 * The palette while it is showing a pushed view.
 *
 * The query lives here rather than in the shell so that entering or leaving a
 * level starts the new level's search clean — the level owns the question being
 * asked, and a stale query would ask it of the wrong list. A level that was
 * opened to show all the results of the root starts with that search.
 */
export function OsPaletteViewStack({
  client,
  dispatch,
  viewId,
  initialSearch = EMPTY_SEARCH,
  breadcrumb,
  onPop,
  onDismiss,
  openDomainRow,
}: OsPaletteViewStackProps) {
  const locale = useLocale();
  const [owned, setOwned] = useState({ viewId, search: initialSearch });
  if (owned.viewId !== viewId) {
    setOwned({ viewId, search: initialSearch });
  }
  const definition = paletteViewDefinition(viewId, locale);
  const shell = {
    breadcrumb,
    client,
    dispatch,
    query: owned.search.query,
    searchAllProjects: owned.search.searchAllProjects,
    onQueryChange: (query: string) =>
      setOwned({
        viewId,
        // A new search starts in the scope that the palette opened on.
        search: query.trim() === "" ? { ...EMPTY_SEARCH, query } : { ...owned.search, query },
      }),
    onPop,
    onDismiss,
  };
  if (viewId === "sessions") {
    return <SessionsPaletteViewFrame {...shell} />;
  }
  if (viewId === "profiles") {
    return <ProfilesPaletteViewFrame {...shell} />;
  }
  if (definition?.domainTitle) {
    return (
      <DomainPaletteViewFrame
        key={viewId}
        {...shell}
        openDomainRow={openDomainRow}
        viewId={viewId}
      />
    );
  }
  return <DeclarativePaletteViewFrame key={viewId} {...shell} viewId={viewId} />;
}

/** A view the catalog offers that this client cannot render — named, never blank. */
export function OsPaletteViewUnavailable({
  breadcrumb,
  onPop,
  viewId,
}: {
  breadcrumb: PaletteBreadcrumb;
  onPop: () => void;
  viewId: string;
}) {
  const locale = useLocale();
  return (
    <OsPaletteViewShell
      breadcrumb={breadcrumb}
      content={{
        rows: [],
        header: null,
        empty: (
          <p className="px-4 py-8 text-center text-pretty wrap-anywhere text-small-body text-muted-foreground">
            {m.shell_view_is_not_available_in_this_client(
              { parseExtensionName: parseExtensionName(viewId) ?? viewId },
              { locale }
            )}
          </p>
        ),
        note: null,
        backHint: m.shell_back({}, { locale }),
        resetKey: viewId,
        onEmptyQueryBackspace: () => false,
      }}
      definition={unavailableDefinition(viewId, locale)}
      query=""
      onPop={onPop}
      onQueryChange={() => {}}
    />
  );
}

function unavailableDefinition(viewId: string, locale: Locale = getLocale()) {
  return {
    id: viewId,
    title: m.shell_unavailable({}, { locale }),
    icon: OS_APP_DESCRIPTORS.session.icon,
    placeholder: m.shell_search({}, { locale }),
    enterHint: m.shell_open({}, { locale }),
    description: m.shell_this_view_isnt_available_here({}, { locale }),
  };
}
