import { useState, type Ref } from "react";
import { useBrowserPlaces } from "../hooks/use-browser-places";
import type { BrowserChipProps } from "../hooks/use-browser-control-state";
import type { BrowserLoadStage } from "../hooks/use-browser-load-stage";
import type { BrowserWindowOptions, BrowserWindowState } from "../hooks/use-browser-window";
import { browserLocation } from "../lib/browser-address";
import type { BrowserTab } from "../types";
import { BrowserChromeBar } from "./browser-chrome-bar";
import { BrowserDownloads } from "./browser-downloads";

interface BrowserPageToolbarProps {
  app: BrowserWindowOptions;
  tab: BrowserTab;
  view: BrowserWindowState;
  addressRef: Ref<HTMLInputElement>;
  control?: BrowserChipProps;
  loadStage: BrowserLoadStage;
}

/** The address bar of the page on screen. */
export function BrowserPageToolbar({
  app,
  tab,
  view,
  addressRef,
  control,
  loadStage,
}: BrowserPageToolbarProps) {
  // The suggestions close with the focus, so only a focused field reads the servers and the visits.
  const [focused, setFocused] = useState(false);
  const places = useBrowserPlaces(app, tab, focused && !app.readOnly);
  const { stop, locked } = view.chrome;
  return (
    <BrowserChromeBar
      {...view.chrome}
      control={control}
      load={{
        stage: loadStage,
        host: browserLocation(view.loadingUrl).host,
        onStop: locked ? undefined : stop,
      }}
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
