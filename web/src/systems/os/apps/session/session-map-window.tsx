import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { Plus } from "@compozy/ui/icons";
import { createElement, type ReactNode } from "react";

import { Button, useTopbarSlot } from "@compozy/ui";

import { useDeferredComponent } from "@/hooks/use-deferred-component";
import { deferComponent } from "@/lib/defer-component";
import {
  DEFAULT_SESSION_LIST_FILTERS,
  SessionListFilterButton,
  SessionListFilterChips,
  SessionWindowViewControls,
} from "@/systems/session";
import type { AllComputersSessionCatalog } from "@/systems/session/catalog";
import { SessionListModelProvider } from "@/systems/session/components/session-list/session-list-model-provider";

import { OsSessionsDeriveHost } from "../../components/os-sessions-derive-host";
import { useSessionMapWindow } from "./hooks/use-session-map-window";
import { useSessionWindowSize } from "./hooks/use-session-window-size";
import type { SessionMapBodyProps } from "./session-map-body";
import { SessionMapSkeleton } from "./session-map-skeleton";

/** Under this width the head keeps only the icons. The window buttons need the rest. */
const ICONS_ONLY_PX = 560;

// The map and its styles are large. Only a window that shows the map loads them.
const DeferredMapBody = deferComponent(() =>
  import("./session-map-body").then(module => module.SessionMapBody)
);
const DeferredStylePicker = deferComponent(() =>
  import("@/systems/fleet/chrome/style-picker").then(module => module.StylePicker)
);

export interface SessionMapWindowProps {
  windowId: string;
  /** The window's session view, shown in the drawer while the route asks for it. */
  session: ReactNode;
}

/**
 * The session window in Map mode: every session of every computer on one map, with the session
 * panel of the board beside it. The filters of the window apply. The order, the groups and the
 * columns of the other views mean nothing here, so their menu is not in the head.
 */
export function SessionMapWindow({ windowId, session }: SessionMapWindowProps) {
  const locale = useLocale();
  const { setBody, phone, width } = useSessionWindowSize();
  const map = useSessionMapWindow(windowId);
  const iconsOnly = width !== null && width < ICONS_ONLY_PX;
  const labels = labelFilterOf(map.catalog);

  useTopbarSlot({
    start: (
      <SessionWindowViewControls
        compact={iconsOnly ? "icon" : phone}
        onManageComputers={map.manageComputers}
        onValueChange={map.setView}
        value={map.view}
        windowScopeId={windowId}
      />
    ),
    crumb: m.shell_apps_sessions({}, { locale }),
    actions: (
      <>
        {labels ? (
          <SessionListModelProvider>
            <SessionListFilterButton {...LABELS_ONLY} labels={labels} />
          </SessionListModelProvider>
        ) : null}
        <DeferredStylePicker iconOnly={iconsOnly} onChange={map.setStyleId} value={map.styleId} />
        <Button
          aria-label={m.shell_apps_new_session({}, { locale })}
          data-testid="session-map-new-session"
          onClick={map.newSession}
          size={phone ? "icon-sm" : "sm"}
          type="button"
          variant="secondary"
        >
          <Plus aria-hidden="true" data-icon="inline-start" />
          {!phone && m.shell_apps_new_session({}, { locale })}
        </Button>
      </>
    ),
  });

  return (
    <OsSessionsDeriveHost workspaceId={map.workspaceId}>
      {() => (
        <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden" ref={setBody}>
          <MapBody
            catalog={map.catalog}
            computerId={map.computerId}
            drawerOpen={map.drawerOpen}
            filters={
              labels && map.catalog.labelState.hasFilters ? (
                <div className="pt-2">
                  <SessionListModelProvider>
                    <SessionListFilterChips {...LABELS_ONLY} labels={labels} />
                  </SessionListModelProvider>
                </div>
              ) : null
            }
            onExpand={() => map.setView("list")}
            onNewSession={map.newSession}
            session={session}
            sessionId={map.sessionId}
            styleId={map.styleId}
            width={width}
            windowId={windowId}
          />
        </div>
      )}
    </OsSessionsDeriveHost>
  );
}

/** The filter controls of the list, with only the labels in them. The board does the same. */
const LABELS_ONLY = {
  agents: [],
  filters: DEFAULT_SESSION_LIST_FILTERS,
  onChange: () => undefined,
  projects: null,
  testIdPrefix: "session-map",
};

/** Null when no computer can filter by labels. */
function labelFilterOf({ labelState, labelSources }: AllComputersSessionCatalog) {
  if (labelSources.allUnsupported) return null;
  return {
    view: labelState.view,
    facets: labelSources.facets,
    multiSource: labelSources.sources.length > 1,
    allUnsupported: labelSources.allUnsupported,
    onChange: labelState.setView,
    onClear: labelState.clearFilters,
  };
}

function MapBody(props: SessionMapBodyProps) {
  const { component } = useDeferredComponent(DeferredMapBody);
  return component === null ? <SessionMapSkeleton /> : createElement(component, props);
}
