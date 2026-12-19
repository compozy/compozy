import { useEffect, useState } from "react";
import { useSearch } from "@protohq/cli";
import { checkout, signIn, tabs } from "@/systems/browser/mocks/browser-fixtures";
import { visit, type Scene } from "../navigation";

export type TabScene = Scene & { mode?: "start" | "devices" | "annotate"; initialAddress?: string };

function initialUrl(state: string) {
  if (state === "idle" || state === "empty") return "";
  if (state === "blocked") return "file:///etc/hosts";
  if (state === "unreachable") return "http://localhost:8080";
  if (["login", "protected"].includes(state)) return signIn;
  if (["remote", "degraded", "reconnecting"].includes(state)) return tabs[2]?.url ?? checkout;
  return checkout;
}

function initialOwner(state: string) {
  if (state === "agent") return "Atlas";
  if (state === "viewer") return "Another viewer";
  return state === "human" || state === "login" ? "You" : "";
}

function tabAccess(state: string, viewer: boolean, owner: string, stage: string) {
  const pending = state === "login";
  const tainted = state === "protected";
  const remote = ["remote", "degraded", "reconnecting"].includes(state);
  const reconnect = state === "reconnecting";
  const incognito = state === "incognito";
  const watching = !!owner && owner !== "You";
  const locked = viewer || watching || reconnect;

  const active = !stage && !reconnect && !(viewer && tainted);
  const profile = incognito ? "Incognito" : tainted || pending ? "staging-admin" : undefined;

  return { active, locked, profile, pending, tainted, remote, reconnect, watching };
}

function useTabNavigation(
  { state, mode, initialAddress }: Omit<TabScene, "viewer">,
  params: URLSearchParams,
  setFind: (show: boolean) => void
) {
  const [history, setHistory] = useState(() => [
    "",
    initialAddress ?? params.get("url") ?? initialUrl(state),
  ]);
  const [index, setIndex] = useState(1);
  const url = history[index] ?? "";
  const [stage, setStage] = useState(mode === "start" ? state : "");

  const loading = ["restoring", "retrying", "loading"].includes(stage);
  function show(next: string) {
    const safe =
      /^https?:\/\//i.test(next) && !/^https?:\/\/([^/]+\.)?compozy\.run(\/|$)/i.test(next);
    setStage(
      !next ? "idle" : !safe ? "blocked" : next.includes("localhost:8080") ? "unreachable" : ""
    );
    setFind(false);
  }

  function navigate(next: string) {
    setHistory([...history.slice(0, index + 1), next]);
    setIndex(index + 1);
    show(next);
  }

  function go(nextIndex: number) {
    setIndex(nextIndex);
    show(history[nextIndex] ?? "");
  }
  const back = () => go(index - 1);
  const forward = index < history.length - 1 ? () => go(index + 1) : undefined;
  const reload = () => (loading ? navigate("") : show(url));

  return { url, stage, loading, navigate, back, forward, reload };
}

function useTabShortcuts(
  active: boolean,
  locked: boolean,
  mode: TabScene["mode"],
  setFind: (show: boolean) => void
) {
  useEffect(() => {
    function shortcut(event: KeyboardEvent) {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "f" && active) {
        event.preventDefault();
        setFind(true);
      }
      if (event.key === "Escape") setFind(false);
      if (
        event.key === "v" &&
        !locked &&
        active &&
        !mode &&
        !event.metaKey &&
        !event.ctrlKey &&
        !(event.target instanceof HTMLInputElement || event.target instanceof HTMLTextAreaElement)
      )
        visit("annotate");
    }
    window.addEventListener("keydown", shortcut);
    return () => window.removeEventListener("keydown", shortcut);
  }, [active, locked, mode, setFind]);
}

export function useBrowserTab({ state, viewer, mode, initialAddress }: TabScene) {
  const params = new URLSearchParams(useSearch());
  const captcha = params.get("captcha");
  const [owner, setOwner] = useState(() => initialOwner(state));
  const [zoom, setZoom] = useState(100);
  const [appearance, setAppearance] = useState("System");
  const [drawer, setDrawer] = useState(() => ["logs", "journal", "incognito"].includes(state));
  const [dialog, setDialog] = useState("");
  const [desktop, setDesktop] = useState(
    () =>
      ["desktop", "devtools", "find", "crash", "retrying"].includes(state) ||
      (!!mode && mode !== "start")
  );
  const [devtools, setDevtools] = useState(state === "devtools");
  const [find, setFind] = useState(state === "find");
  const [query, setQuery] = useState("Pay");
  const navigation = useTabNavigation({ state, mode, initialAddress }, params, setFind);
  const { active, locked, profile, pending, tainted, remote, reconnect, watching } = tabAccess(
    state,
    viewer,
    owner,
    navigation.stage
  );
  function more(action: string) {
    switch (action) {
      case "journal":
        setDrawer(!drawer);
        break;
      case "screenshot":
        visit("session", "screenshot");
        break;
      case "find":
        setFind(true);
        break;
      case "devtools":
        setDevtools(!devtools);
        break;
      case "annotate":
        visit(mode === "annotate" ? "tab" : "annotate");
        break;
      case "device":
        visit("devices", mode === "devices" && state !== "fill" ? "fill" : "phone");
        break;
      default:
        setDialog(action);
    }
  }

  useTabShortcuts(active, locked, mode, setFind);

  return {
    ...navigation,
    owner,
    setOwner,
    zoom,
    setZoom,
    appearance,
    setAppearance,
    drawer,
    setDrawer,
    dialog,
    setDialog,
    desktop,
    setDesktop,
    devtools,
    setDevtools,
    find,
    setFind,
    query,
    setQuery,
    pending,
    tainted,
    remote,
    reconnect,
    watching,
    locked,
    active,
    profile,
    more,
    captcha,
  };
}
