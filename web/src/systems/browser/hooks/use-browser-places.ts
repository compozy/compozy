import { useWindowQuery } from "@/hooks/use-window-query";
import { useLocale } from "@compozy/i18n/react";
import { browserLocation, browserPageTitle } from "../lib/browser-address";
import { emptyAddressSources, type AddressSources } from "../lib/browser-address-suggestions";
import { browserGroupName, browserPageTab } from "../lib/browser-tab-groups";
import { browserQueries } from "../lib/query-options";
import type { BrowserTab, BrowserWindowAppProps } from "../types";
import { useBrowserDevServers } from "./use-browser-dev-servers";
import { useBrowserHomeTabs } from "./use-browser-home";

/** What the address field of a page can offer: the other tabs, local servers and recent visits. */
export function useBrowserPlaces(
  app: BrowserWindowAppProps,
  tab: BrowserTab,
  enabled: boolean
): AddressSources {
  const locale = useLocale();
  const { tabs } = useBrowserHomeTabs(app, tab.home_session_id ?? "", { enabled });
  const servers = useBrowserDevServers(app, enabled);
  const recent = useWindowQuery({
    ...browserQueries.recentVisits(app),
    enabled: enabled && Boolean(app.workspaceId),
  });
  if (!enabled) return emptyAddressSources;
  return {
    tabs: tabs.flatMap(item => {
      if (item.tab_id === tab.tab_id) return [];
      const { id, title, url, icon, asleep } = browserPageTab(item, {}, locale);
      const session = browserGroupName(item.group, locale) || undefined;
      return { id, title, url, icon, asleep, session };
    }),
    servers: (servers.data?.servers ?? []).map(({ url, label }) => ({
      url,
      title: label || browserLocation(url).host,
    })),
    recent: (recent.data?.visits ?? []).map(({ url, title }) => ({
      url,
      title: browserPageTitle(title, url, locale),
    })),
  };
}
