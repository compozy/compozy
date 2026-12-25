import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_layout";
import { useLocale } from "@compozy/i18n/react";
import { ArrowLeft, ArrowRight, Pin, PinOff, X } from "@compozy/ui/icons";

import { Button, Eyebrow, PropertyRow } from "@compozy/ui";

import {
  closeLayoutTab,
  moveLayoutTab,
  replaceLayoutTabRoot,
  setLayoutDefaultTab,
  setLayoutTabPinned,
} from "../../lib/window-manager-layout-mutations";
import {
  findLayoutLeaf,
  findLayoutParentSplit,
  layoutNodeWindowIds,
} from "../../lib/window-manager-layout-tree";
import { layoutWindowFace } from "../../lib/window-manager-layout-window-face";
import type {
  WindowManagerLayoutDesktop,
  WindowManagerLayoutDocument,
  WindowManagerLayoutTab,
} from "../../lib/window-manager-layout-types";
import { LayoutInspectorSplit } from "./layout-inspector-node";
import { LayoutInspectorWindow } from "./layout-inspector-window";

interface LayoutInspectorProps {
  document: WindowManagerLayoutDocument;
  desktop: WindowManagerLayoutDesktop;
  tab: WindowManagerLayoutTab;
  windowId: string | null;
  onChange: (next: WindowManagerLayoutDocument) => void;
  onReveal: (tabId: string, windowId: string | null) => void;
}

/** The tab on the canvas, and — when one is picked — a window of it and the split it sits in. */
export function LayoutInspector({
  document,
  desktop,
  tab,
  windowId,
  onChange,
  onReveal,
}: LayoutInspectorProps) {
  const locale = useLocale();

  const leaf = windowId === null ? null : findLayoutLeaf(tab.root, windowId);
  if (leaf === null) {
    return (
      <InspectorShell subtitle={tab.id} title={tabTitle(document, tab, locale)}>
        <LayoutInspectorTab desktop={desktop} document={document} tab={tab} onChange={onChange} />
      </InspectorShell>
    );
  }
  const split = findLayoutParentSplit(tab.root, leaf.id);
  const window = document.windows[leaf.windowId];
  const face = layoutWindowFace(window, leaf.windowId, locale);
  return (
    <InspectorShell subtitle={`${leaf.windowId} · ${face.detail}`} title={face.title}>
      <LayoutInspectorWindow
        desktop={desktop}
        document={document}
        tab={tab}
        windowId={leaf.windowId}
        onChange={onChange}
        onReveal={onReveal}
      />
      {split ? (
        <LayoutInspectorSplit
          root={tab.root}
          split={split}
          onRootChange={root => onChange(replaceLayoutTabRoot(document, desktop.id, tab.id, root))}
        />
      ) : null}
    </InspectorShell>
  );
}

function tabTitle(
  document: WindowManagerLayoutDocument,
  tab: WindowManagerLayoutTab,
  locale: Locale = getLocale()
): string {
  const lead = layoutNodeWindowIds(tab.root)[0] ?? "";
  return layoutWindowFace(document.windows[lead], lead, locale).title;
}

function LayoutInspectorTab({
  document,
  desktop,
  tab,
  onChange,
}: {
  document: WindowManagerLayoutDocument;
  desktop: WindowManagerLayoutDesktop;
  tab: WindowManagerLayoutTab;
  onChange: (next: WindowManagerLayoutDocument) => void;
}) {
  const locale = useLocale();

  const windows = layoutNodeWindowIds(tab.root).length;
  const index = desktop.tabs.findIndex(candidate => candidate.id === tab.id);
  const area = desktop.tabs.filter(candidate => candidate.pinned === tab.pinned);
  const areaIndex = area.findIndex(candidate => candidate.id === tab.id);
  const opensHere = desktop.activeTabId === tab.id;
  const commit = (next: WindowManagerLayoutDocument) => {
    if (next !== document) onChange(next);
  };

  return (
    <>
      <section className="flex flex-col gap-2">
        <Eyebrow className="text-faint">{m.settings_layout_tab({}, { locale })}</Eyebrow>
        <div>
          <PropertyRow label={m.settings_layout_position({}, { locale })} mono>
            {m.settings_layout_value_of_length(
              { value: String(index + 1), length: desktop.tabs.length },
              { locale }
            )}
          </PropertyRow>
          <PropertyRow label={m.settings_layout_windows({}, { locale })} mono>
            {windows}
          </PropertyRow>
          <PropertyRow label={m.settings_layout_pinned({}, { locale })}>
            {tab.pinned
              ? m.settings_layout_yes({}, { locale })
              : m.settings_layout_no({}, { locale })}
          </PropertyRow>
          <PropertyRow label={m.settings_layout_opens_on_this_tab({}, { locale })}>
            {opensHere
              ? m.settings_layout_yes({}, { locale })
              : m.settings_layout_no({}, { locale })}
          </PropertyRow>
        </div>
        <p className="text-form-label leading-normal text-subtle">
          {m.settings_layout_click_a_window_to_swap_it_split_beside({}, { locale })}
        </p>
      </section>

      <section className="flex flex-wrap gap-1.5">
        <Button
          aria-label={m.settings_layout_move_tab_left({}, { locale })}
          data-testid="layout-tab-move-left"
          disabled={areaIndex <= 0}
          size="icon-xs"
          type="button"
          variant="secondary"
          onClick={() => commit(moveLayoutTab(document, desktop.id, tab.id, -1))}
        >
          <ArrowLeft aria-hidden="true" className="size-3.5" />
        </Button>
        <Button
          aria-label={m.settings_layout_move_tab_right({}, { locale })}
          data-testid="layout-tab-move-right"
          disabled={areaIndex === area.length - 1}
          size="icon-xs"
          type="button"
          variant="secondary"
          onClick={() => commit(moveLayoutTab(document, desktop.id, tab.id, 1))}
        >
          <ArrowRight aria-hidden="true" className="size-3.5" />
        </Button>
        <Button
          data-testid="layout-tab-pin"
          size="xs"
          type="button"
          variant="secondary"
          onClick={() => commit(setLayoutTabPinned(document, desktop.id, tab.id, !tab.pinned))}
        >
          {tab.pinned ? (
            <PinOff aria-hidden="true" className="size-3.5" />
          ) : (
            <Pin aria-hidden="true" className="size-3.5" />
          )}
          {tab.pinned
            ? m.settings_layout_unpin({}, { locale })
            : m.settings_layout_pin({}, { locale })}
        </Button>
        <Button
          data-testid="layout-tab-default"
          disabled={opensHere}
          size="xs"
          type="button"
          variant="secondary"
          onClick={() => commit(setLayoutDefaultTab(document, desktop.id, tab.id))}
        >
          {m.settings_layout_open_desktop_here({}, { locale })}
        </Button>
        <Button
          data-testid="layout-tab-close"
          disabled={desktop.tabs.length < 2}
          size="xs"
          type="button"
          variant="ghost"
          onClick={() => commit(closeLayoutTab(document, desktop.id, tab.id))}
        >
          <X aria-hidden="true" className="size-3.5" />
          {m.settings_layout_close_tab({}, { locale })}
        </Button>
      </section>
      {desktop.tabs.length < 2 ? (
        <p className="text-form-hint text-subtle">
          {m.settings_layout_a_desktop_keeps_at_least_one_tab({}, { locale })}
        </p>
      ) : null}
    </>
  );
}

function InspectorShell({
  title,
  subtitle,
  children,
}: {
  title: string;
  subtitle: string;
  children: React.ReactNode;
}) {
  const locale = useLocale();

  return (
    <aside
      aria-label={m.settings_layout_selection_inspector({}, { locale })}
      className="flex min-w-0 flex-1 flex-col border-line-soft bg-sunken"
      data-testid="layout-inspector"
    >
      <header className="border-b border-line-soft px-3.5 py-3">
        <h3 className="truncate text-body font-medium text-fg">{title}</h3>
        <p className="mt-0.5 font-mono text-mono-id break-all text-faint">{subtitle}</p>
      </header>
      <div className="flex min-h-0 flex-1 flex-col gap-3.5 overflow-y-auto px-3.5 py-3">
        {children}
      </div>
    </aside>
  );
}
