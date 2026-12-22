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
  // The suggestions close with the focus, so only a focused field reads the servers and the visits.
  const [focused, setFocused] = useState(false);
  const places = useBrowserPlaces(app, tab, focused && !app.readOnly);
  return (
    <BrowserChromeBar
      {...view.chrome}
      addressRef={addressRef}
      onAddressFocusChange={setFocused}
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
