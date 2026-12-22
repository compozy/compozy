import type { Ref } from "react";
import type { BrowserWindowOptions, BrowserWindowState } from "../hooks/use-browser-window";
import type { BrowserTab } from "../types";
import { BrowserChromeBar } from "./browser-chrome-bar";
import { BrowserDownloads } from "./browser-downloads";

interface BrowserPageToolbarProps {
  app: BrowserWindowOptions;
  tab: BrowserTab;
  view: BrowserWindowState;
  addressRef: Ref<HTMLInputElement>;
}

/** The address bar of the page on screen. */
export function BrowserPageToolbar({ app, view, addressRef }: BrowserPageToolbarProps) {
  return (
    <BrowserChromeBar
      {...view.chrome}
      addressRef={addressRef}
      searchUrl={app.searchUrl}
      downloads={view.downloads.items.length ? <BrowserDownloads {...view.downloads} /> : null}
    />
  );
}
