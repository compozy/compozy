import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";

import type { StartProps } from "../components/browser-start-page";
import type { StartTab } from "../components/browser-start-tabs";
import { origin, session } from "./browser-fixtures";
import { manyStartTabs, startTabs } from "./browser-tabs";

const noop = () => undefined;
const stuck = ["story", "stripe"];
export function startFixture(state: string, readOnly = false): StartProps {
  const listed: StartTab[] =
    state === "scale"
      ? manyStartTabs
      : ["idle", "limit"].includes(state)
        ? startTabs
        : state === "close-failed"
          ? startTabs.filter(tab => stuck.includes(tab.id))
          : [];
  const tabs = listed.map((tab): StartTab => ({
    ...tab,
    canClose: !readOnly,
    session: tab.group.label || undefined,
    deadline: tab.need === "sign_in" ? new Date(Date.now() + 240000).toISOString() : undefined,
  }));
  const locale = getLocale();
  return {
    tabs,
    readOnly,
    profile: "default",
    profiles: [
      { id: "default", name: m.browser_default({}, { locale }) },
      { id: "work", name: "Work" },
      { id: "incognito", name: m.browser_incognito({}, { locale }) },
    ],
    servers:
      tabs.length || state === "servers"
        ? [{ title: ":6006 · Storybook", url: "http://localhost:6006", detail: session }]
        : [],
    recent: tabs.length
      ? [{ title: "Order confirmation", url: origin + "/confirmation", detail: "12 min ago" }]
      : [],
    loading: state === "loading",
    listError: state === "error",
    noProject: state === "project",
    limit: state === "limit",
    closeFailures: state === "close-failed" ? stuck.length : 0,
    error: state === "failed" ? "Chromium could not install." : undefined,
    installing:
      state === "installing" ? { bytes_downloaded: 67108864, bytes_total: 104857600 } : undefined,
    setup: state === "setup" ? "compozy browser setup" : undefined,
    queued: state === "installing",
    onProfile: noop,
    onOpen: noop,
    onOpenTab: noop,
    onJournal: noop,
    onSettings: noop,
    onChoose: noop,
    onRetry: noop,
    onReload: noop,
    onClose: noop,
  };
}
