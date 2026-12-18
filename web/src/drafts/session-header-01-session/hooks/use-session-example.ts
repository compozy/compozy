import { useState } from "react";

import {
  initialSession,
  sessionSource,
  sessions,
  studio,
  type Example,
  type ExampleMessage,
} from "@/systems/session/mocks/session-header-fixtures";
import { SESSION_LINK_SETS } from "@/systems/session/mocks/session-links-fixtures";
import { useFixtureLinks } from "../../always-on-agents-shared/hooks/use-fixture-links";
import { useMediaQuery } from "../../always-on-agents-shared/hooks/use-media-query";
import type { HeaderProps, Mode, Panel } from "../header";

function newSession(scope: string): Example | undefined {
  const template = scope === studio.id ? sessions[0] : sessions.find(row => row.id === "copy");
  if (!template) return;
  return {
    ...template,
    id: crypto.randomUUID(),
    title: "New session",
    answer: "",
    prompt: "",
    prNumber: undefined,
    panels: undefined,
    sideChats: undefined,
    branch: undefined,
    state: "idle" as const,
    column: "in_review" as const,
    updatedLabel: "now",
    minutesAgo: 0,
  };
}

function useExampleSessions(state: string, scope: string, offline: boolean) {
  const [rows, setRows] = useState<Example[]>(sessions);
  const [id, setId] = useState(() => initialSession(state));

  const [stops, setStops] = useState<Record<string, boolean>>({});
  const [notes, setNotes] = useState<Record<string, ExampleMessage[]>>({});
  const all = rows.map(row => ({
    ...row,
    computerOffline: !row.isLocal && offline,
    ...(stops[row.id] ? { state: "idle" as const, column: "in_review" as const } : {}),
  }));
  const visible = all.filter(item => scope === "all" || item.computerId === scope);
  const active = all.find(item => item.id === id) ?? all[0];
  if (!active) throw new Error("A session example needs a session.");
  const update = (fields: Partial<Example>) =>
    setRows(current => current.map(row => (row.id === id ? { ...row, ...fields } : row)));

  const stop: HeaderProps["stop"] = processes => {
    if (processes === "terminate" && active.stopContext) {
      update({ stopContext: { ...active.stopContext, runningProcesses: 0, processPorts: [] } });
    }
    setStops({ ...stops, [id]: true });
  };
  const send: HeaderProps["send"] = message => {
    setStops({ ...stops, [id]: false });
    setNotes({
      ...notes,
      [id]: [...(notes[id] ?? []), { id: crypto.randomUUID(), text: message }],
    });
    update({
      state: "running",
      column: "in_progress",
      title: active.title === "New session" ? message : active.title,
    });
  };
  return {
    active,
    all,
    visible,
    update,
    setId,
    stop,
    send,
    stopped: Boolean(stops[id]),
    messages: notes[id] ?? [],
    add: (row: Example) => setRows(current => [row, ...current]),
  };
}

export function useSessionExample(state: string, viewer: boolean) {
  const phone = useMediaQuery("(max-width: 719px)");
  const compact = useMediaQuery("(max-width: 1039px)");
  const wide = useMediaQuery("(min-width: 1280px)");
  const [sidebar, setSidebar] = useState(true);
  const [drawer, setDrawer] = useState(false);
  const [scope, setScope] = useState("all");
  const [mode, setMode] = useState<Mode>("list");
  const [offline, setOffline] = useState(() => state.endsWith("offline"));
  const [panel, setPanel] = useState<Panel | null>(null);
  const links = useFixtureLinks(SESSION_LINK_SETS.mixed);
  const [linkDialog, setLinkDialog] = useState(false);
  const { active, all, visible, update, setId, stop, send, stopped, messages, add } =
    useExampleSessions(state, scope, offline);
  const id = active.id;
  const computer = offline
    ? { ...studio, status: "offline" as const, lastConnectedLabel: "12m ago", load: null }
    : studio;
  const openSession = (next: string) => {
    setPanel(null);
    setMode("list");
    setDrawer(false);
    setId(next);
  };
  const select = (next: string) => {
    if (!visible.some(item => item.id === next)) setScope("all");
    openSession(next);
  };
  const create = () => {
    if (viewer) return;
    const next = newSession(scope);
    if (!next) return;
    add(next);
    openSession(next.id);
  };
  const options: HeaderProps = {
    select,
    update,
    links,
    openLinkDialog: () => setLinkDialog(true),
    origin: sessionSource(active, all),
    phone,
    compact,
    wide,
    viewer,
    active,
    all,
    computer,
    rail: compact ? drawer : sidebar,
    toggleRail: () => (compact ? setDrawer(!drawer) : setSidebar(!sidebar)),
    mode,
    setMode: next => {
      setMode(next);
      setPanel(null);
      setDrawer(false);
    },
    scope,
    setScope: next => {
      if (next !== "all" && active.computerId !== next) {
        const first = all.find(row => row.computerId === next);
        if (!first) return;
        setId(first.id);
        setPanel(null);
      }
      setScope(next);
    },
    panel,
    reveal: setPanel,
    menuOpen: state === "a-actions" && id === initialSession(state),
    reconnect: () => setOffline(false),
    stopped,
    stop,
    send,
  };
  return { options, visible, create, linkDialog, setLinkDialog, messages };
}
