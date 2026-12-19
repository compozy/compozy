import type { StartProps } from "../components/browser-start-page";
import type { StartTab } from "../components/browser-start-tabs";
import { checkout, origin, session } from "./browser-fixtures";

const noop = () => undefined;
export function startFixture(state: string, readOnly = false): StartProps {
  const count = state === "scale" ? 50 : state === "limit" ? 32 : state === "idle" ? 3 : 0;
  const tabs = Array.from({ length: count }, (_, index): StartTab => {
    const login = index === 0;
    const agent = index === 1;
    const yours = index === 2;
    return {
      id: "tab-" + index,
      title: login
        ? "Team sign-in"
        : agent
          ? "Checkout"
          : yours
            ? "Order history"
            : "Order " + index,
      url: agent ? checkout : origin + "/orders/" + index,
      status: login
        ? "Needs sign-in"
        : agent
          ? "Atlas is driving · " + session
          : yours
            ? "You are driving"
            : "Idle 4 min",
      group: login ? "Needs you" : agent ? "Agents driving" : yours ? "Yours" : "Idle",
      tone: login ? "attn" : agent ? "info" : yours ? "success" : "faint",
      session: agent ? session : undefined,
      profile: agent ? "Staging" : undefined,
      deadline: login ? new Date(Date.now() + 240000).toISOString() : undefined,
      canClose: !readOnly,
    };
  });
  if (state === "idle")
    tabs.push({
      id: "tab-dormant",
      title: "Deployment preview",
      url: origin + "/preview",
      group: "Dormant",
      status: "Dormant",
      tone: "faint",
      canClose: !readOnly,
    });
  return {
    tabs,
    readOnly,
    profile: "default",
    profiles: [
      { id: "default", name: "Default" },
      { id: "work", name: "Work" },
      { id: "incognito", name: "Incognito" },
    ],
    servers: count
      ? [{ title: ":6006 · Storybook", url: "http://localhost:6006", detail: session }]
      : [],
    recent: count
      ? [{ title: "Order confirmation", url: origin + "/confirmation", detail: "12 min ago" }]
      : [],
    loading: state === "loading",
    listError: state === "error",
    noProject: state === "project",
    limit: state === "limit",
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
    onClose: async () => undefined,
  };
}
