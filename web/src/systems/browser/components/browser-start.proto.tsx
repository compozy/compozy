import { definePrototype, type PrototypeProps } from "@protohq/cli";
import type { BrowserLoginImport } from "../hooks/use-browser-login-import";
import {
  LOGIN_CARD_STATES,
  LOGIN_SITES_STATES,
  loginImportFixture,
} from "../mocks/browser-login-import";
import { startFixture } from "../mocks/browser-start";
import { BrowserLoginImportCard } from "./browser-login-import-card";
import { BrowserStartPage } from "./browser-start-page";

export const meta = definePrototype({
  title: "Browser start",
  spec: "browser-ux",
  surface: "S2",
  route: "/browser",
  roles: ["operator", "viewer"],
  states: [
    { id: "idle", label: "Needs you, then the groups of the strip" },
    { id: "empty", label: "Empty Browser" },
    { id: "servers", label: "Empty session Browser with dev servers" },
    { id: "scale", label: "50 tabs" },
    { id: "close-failed", label: "Two tabs could not close" },
    { id: "loading", label: "Loading tabs" },
    { id: "installing", label: "Installing Chromium" },
    { id: "setup", label: "Host setup" },
    { id: "failed", label: "Engine unavailable" },
    { id: "error", label: "Tab list unavailable" },
    { id: "project", label: "Choose a project" },
    { id: "limit", label: "Tab limit" },
    { id: "login-offer", label: "Browser logins: offer" },
    { id: "login-source-browser", label: "Browser logins: choose Chrome or Dia" },
    {
      id: "login-source-browser-profile",
      label: "Browser logins: choose the browser and its profile",
    },
    { id: "login-chrome-profile", label: "Browser logins: choose the Chrome profile" },
    { id: "login-prompt", label: "Browser logins: wait for macOS" },
    { id: "login-importing", label: "Browser logins: import runs" },
    { id: "login-done", label: "Browser logins: imported" },
    { id: "login-sync-paused", label: "Browser logins: imported, sync paused" },
    { id: "login-denied", label: "Browser logins: macOS access denied" },
    { id: "login-file-access", label: "Browser logins: Chrome not readable" },
    { id: "login-file-access-dia", label: "Browser logins: Dia not readable" },
    { id: "login-format-unknown", label: "Browser logins: update needed" },
    { id: "login-empty", label: "Browser logins: none found" },
    { id: "sites-loading", label: "Choose sites: loading" },
    { id: "sites-list", label: "Choose sites" },
    { id: "sites-many-sites", label: "Choose sites: 5,000 sites" },
    { id: "sites-none-selected", label: "Choose sites: none selected" },
    { id: "sites-error", label: "Choose sites: not readable" },
  ],
});

const CARDS: Record<string, Partial<BrowserLoginImport>> = LOGIN_CARD_STATES;
const DIALOGS: Record<string, Partial<BrowserLoginImport>> = LOGIN_SITES_STATES;

function loginState(state: string) {
  const [group, name] = [state.slice(0, 6), state.slice(6)];
  if (group === "login-") return CARDS[name];
  return group === "sites-" ? DIALOGS[name] : undefined;
}

export default function Prototype({ state, role }: PrototypeProps) {
  const readOnly = role === "viewer";
  const login = loginState(state);
  const page = startFixture(login ? "idle" : state, readOnly);
  return (
    <BrowserStartPage
      key={state + role}
      {...page}
      loginImport={
        login && !readOnly ? (
          <BrowserLoginImportCard login={loginImportFixture(login)} onSettings={page.onSettings} />
        ) : undefined
      }
    />
  );
}
