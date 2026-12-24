import { contextBridge, ipcRenderer, webFrame } from "electron";

import { reportPageKeys, reportPaste } from "./guest-key-report";
import { restorePrompt } from "./page-prompt";

reportPageKeys(ipcRenderer);
reportPaste(ipcRenderer);

interface PickSession {
  tab_id: string;
  annotation_session_id: string;
}

let stop: (() => void) | undefined;

ipcRenderer.on("browser:pick-mode", (_event, session: PickSession | null) => {
  stop?.();
  if (!session?.tab_id || !session.annotation_session_id || window !== window.top) return;
  const host = document.createElement("div");
  host.popover = "manual";
  const root = host.attachShadow({ mode: "closed" });
  const sheet = new CSSStyleSheet();
  sheet.replaceSync(`
    :host { position:fixed!important; inset:0!important; width:100vw!important; height:100vh!important;
      pointer-events:none!important; border:0!important; padding:0!important; background:transparent!important; }
    div { position:fixed; outline:2px solid Highlight; background:color-mix(in srgb, Highlight 12%, transparent); }
  `);
  root.adoptedStyleSheets = [sheet];
  const highlight = document.createElement("div");
  root.append(highlight);
  document.documentElement.append(host);
  host.showPopover();
  const controller = new AbortController();
  const options = { capture: true, signal: controller.signal };
  const finish = () => {
    controller.abort();
    host.remove();
    stop = undefined;
  };
  stop = finish;
  window.addEventListener(
    "pointermove",
    event => {
      if (!event.isTrusted || !(event.target instanceof Element)) return;
      const { left, top, width, height } = event.target.getBoundingClientRect();
      Object.assign(highlight.style, {
        left: left + "px",
        top: top + "px",
        width: width + "px",
        height: height + "px",
      });
    },
    options
  );
  window.addEventListener(
    "click",
    event => {
      if (!event.isTrusted || event.button !== 0) return;
      event.preventDefault();
      event.stopImmediatePropagation();
      ipcRenderer.send("browser:pick", {
        ...session,
        x: event.clientX,
        y: event.clientY,
        isTrusted: true,
      });
      finish();
    },
    options
  );
  window.addEventListener(
    "keydown",
    event => {
      if (!event.isTrusted || event.key !== "Escape") return;
      // The key ends select mode. The page must not also close something with it.
      event.preventDefault();
      event.stopImmediatePropagation();
      ipcRenderer.send("browser:pick-cancel", { ...session, isTrusted: true });
      finish();
    },
    options
  );
  window.addEventListener("pagehide", finish, options);
});

restorePrompt(contextBridge, webFrame);
