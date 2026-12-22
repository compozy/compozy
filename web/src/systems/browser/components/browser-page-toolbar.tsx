import { useState, type Ref } from "react";
import { useBrowserPlaces } from "../hooks/use-browser-places";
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
export function BrowserPageToolbar({ app, tab, view, addressRef }: BrowserPageToolbarProps) {
  // A window that nobody types in does not read the servers and the visits.
  const [typed, setTyped] = useState(false);
  const places = useBrowserPlaces(app, tab, typed && !app.readOnly);
  return (
    <BrowserChromeBar
      {...view.chrome}
      addressRef={addressRef}
      onAddressFocus={() => setTyped(true)}
      places={places}
      searchUrl={app.searchUrl}
      onOpenTab={app.onSelectTab ?? app.onOpenTab}
      popups={view.popups.items}
      onOpenPopup={view.popups.onOpen}
      onAddScreenshot={app.addScreenshot?.(tab)}
      downloads={view.downloads.items.length ? <BrowserDownloads {...view.downloads} /> : null}
    />
  );
}
