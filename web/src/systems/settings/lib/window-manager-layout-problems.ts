import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_layout";
import type {
  WindowManagerLayoutDocument,
  WindowManagerLayoutNode,
  WindowManagerLayoutRoute,
} from "./window-manager-layout-types";

const WEIGHT_TOLERANCE = 1e-6;
const NAV_STACK_LIMIT = 200;

/**
 * The daemon's topology rules for a version 6 document, mirrored so the editor
 * can prove its edits keep a document valid. The daemon stays the authority —
 * Apply still validates there — and `overrides` is left to it, because only the
 * daemon knows the effective config they must yield.
 */
export function layoutDocumentProblems(
  document: WindowManagerLayoutDocument,
  locale: Locale = getLocale()
): string[] {
  const problems: string[] = [];
  const desktopIds = new Set<string>();
  const tabIds = new Set<string>();
  const nodeIds = new Set<string>();
  const shown = new Map<string, { desktopId: string; tabId: string }>();

  if (document.desktops.length === 0)
    problems.push(m.settings_layout_the_layout_needs_at_least_one_desktop({}, { locale }));
  document.desktops.forEach((desktop, index) => {
    if (desktopIds.has(desktop.id))
      problems.push(m.settings_layout_desktop_id_id_is_used_twice({ id: desktop.id }, { locale }));
    desktopIds.add(desktop.id);
    if (desktop.order !== index)
      problems.push(m.settings_layout_desktop_id_is_out_of_order({ id: desktop.id }, { locale }));
    if (
      desktop.tabs.length === 0
        ? desktop.activeTabId !== ""
        : !desktop.tabs.some(tab => tab.id === desktop.activeTabId)
    ) {
      problems.push(
        m.settings_layout_desktop_id_opens_on_a_tab_it_does({ id: desktop.id }, { locale })
      );
    }
    const firstRegular = desktop.tabs.findIndex(tab => !tab.pinned);
    if (firstRegular >= 0 && desktop.tabs.slice(firstRegular).some(tab => tab.pinned)) {
      problems.push(
        m.settings_layout_pinned_tabs_on_desktop_id_are_not_all({ id: desktop.id }, { locale })
      );
    }
    for (const tab of desktop.tabs) {
      if (tabIds.has(tab.id))
        problems.push(m.settings_layout_tab_id_id_is_used_twice({ id: tab.id }, { locale }));
      tabIds.add(tab.id);
      collectNodeProblems(
        tab.root,
        null,
        nodeIds,
        problems,
        windowId => {
          if (shown.has(windowId))
            problems.push(
              m.settings_layout_window_window_id_is_shown_twice({ window_id: windowId }, { locale })
            );
          shown.set(windowId, { desktopId: desktop.id, tabId: tab.id });
        },
        locale
      );
    }
  });

  for (const [key, window] of Object.entries(document.windows)) {
    const place = shown.get(key);
    if (!place)
      problems.push(m.settings_layout_window_key_is_not_shown_in_any_tab({ key }, { locale }));
    if (window.id !== key)
      problems.push(m.settings_layout_window_key_is_stored_under_another_id({ key }, { locale }));
    if (window.app.trim() === "")
      problems.push(m.settings_layout_window_key_has_no_app({ key }, { locale }));
    if (place && (window.desktopId !== place.desktopId || window.tabId !== place.tabId)) {
      problems.push(
        m.settings_layout_window_key_names_a_different_desktop_or_tab({ key }, { locale })
      );
    }
    for (const route of [window.route, ...window.navStack]) {
      if (!isInternalRoute(route))
        problems.push(
          m.settings_layout_window_key_has_a_route_outside_compozyos({ key }, { locale })
        );
    }
    if (window.navStack.length > NAV_STACK_LIMIT) {
      problems.push(
        m.settings_layout_window_key_keeps_more_than_nav_stack_limit(
          {
            key,
            nav_stack_limit: NAV_STACK_LIMIT,
          },
          { locale }
        )
      );
    }
  }
  for (const windowId of shown.keys()) {
    if (!Object.hasOwn(document.windows, windowId)) {
      problems.push(
        m.settings_layout_a_tab_shows_window_window_id_which_the(
          { window_id: windowId },
          { locale }
        )
      );
    }
  }
  return problems;
}

function collectNodeProblems(
  node: WindowManagerLayoutNode,
  parentAxis: string | null,
  nodeIds: Set<string>,
  problems: string[],
  onLeaf: (windowId: string) => void,
  locale: Locale = getLocale()
): void {
  if (nodeIds.has(node.id))
    problems.push(m.settings_layout_node_id_id_is_used_twice({ id: node.id }, { locale }));
  nodeIds.add(node.id);
  if (node.kind === "leaf") {
    onLeaf(node.windowId);
    return;
  }
  if (node.children.length < 2)
    problems.push(
      m.settings_layout_split_id_has_fewer_than_two_members({ id: node.id }, { locale })
    );
  if (node.weights.length !== node.children.length) {
    problems.push(
      m.settings_layout_split_id_needs_one_weight_per_member({ id: node.id }, { locale })
    );
  }
  const total = node.weights.reduce((sum, weight) => sum + weight, 0);
  if (
    node.weights.some(weight => !Number.isFinite(weight) || weight <= 0) ||
    Math.abs(total - 1) > WEIGHT_TOLERANCE
  ) {
    problems.push(
      m.settings_layout_split_id_has_weights_that_are_not_positive({ id: node.id }, { locale })
    );
  }
  if (parentAxis === node.axis)
    problems.push(
      m.settings_layout_split_id_repeats_its_parents_direction({ id: node.id }, { locale })
    );
  for (const child of node.children) {
    collectNodeProblems(child, node.axis, nodeIds, problems, onLeaf, locale);
  }
}

/** An absolute in-app path: no scheme, host, query or fragment, and a JSON-object search. */
function isInternalRoute(route: WindowManagerLayoutRoute): boolean {
  const { pathname, search } = route;
  return (
    pathname.startsWith("/") &&
    !pathname.startsWith("//") &&
    !/[?#]/.test(pathname) &&
    typeof search === "object" &&
    search !== null &&
    !Array.isArray(search)
  );
}
