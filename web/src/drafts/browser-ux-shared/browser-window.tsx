/** The Browser window: its fixed name, the tab strip, the address row, one strip and one page. */
import { Globe } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";
import { Progress, cn, useTopbarSlot } from "@compozy/ui";

import {
  BrowserChromeBar,
  type BrowserChromeBarProps,
} from "@/systems/browser/components/browser-chrome-bar";
import { BrowserStartPage } from "@/systems/browser/components/browser-start-page";
import { startFixture } from "@/systems/browser/mocks/browser-start";
import { OsWindowSurface } from "@/systems/os/components/os-window-surface";

import type { Browser } from "./hooks/use-browser";
import { useTabShortcuts } from "./hooks/use-tab-shortcuts";
import type { Page } from "./model";
import { BrowserPageContent } from "./page-content";
import { siteIcon } from "./site-icons";
import { BrowserUxTabStrip, type TabStripProps } from "./tab-strip";

const ignore = () => undefined;

/** The strip takes the free width of the head. A narrow window drops the title, not the icon. */
const HEAD =
  "gap-3 [&_[data-slot=topbar-context]]:h-full [&_[data-slot=topbar-context]]:flex-1 [&_[data-slot=topbar-context]]:shrink [&_[data-slot=topbar-flex]]:hidden [&_[data-slot=topbar-identity]]:shrink-0 [&_[data-slot=topbar-controls-vsep]]:mx-0 @max-[880px]/browser:[&_[data-slot=topbar-title]]:sr-only";

export interface BrowserWindowProps {
  browser: Browser;
  split?: boolean;
  readOnly?: boolean;
  onClose?: () => void;
  onUnsplit?: () => void;
  strip?: Omit<TabStripProps, "browser" | "readOnly">;
  /** Replaces the address row. Start has none: its own field is the address field. */
  toolbar?: ReactNode;
  toolbarProps?: Partial<BrowserChromeBarProps>;
  /** The control strip and notices between the address row and the page. */
  notices?: ReactNode;
  /** Replaces the page area. */
  children?: ReactNode;
  /** Draws over the page: the agent cursor or the layer that stops input. */
  overlay?: ReactNode;
}

export function BrowserWindow(props: BrowserWindowProps) {
  return (
    <OsWindowSurface
      title="Browser"
      glyph={<Globe className="size-4" />}
      className="@container/browser min-w-0"
      headClassName={HEAD}
      onClose={props.onClose ?? ignore}
      onUnsplit={props.split ? (props.onUnsplit ?? ignore) : undefined}
    >
      <BrowserBody {...props} />
    </OsWindowSurface>
  );
}

function PageToolbar({
  page,
  browser,
  readOnly,
  overrides,
}: {
  page: Page;
  browser: Browser;
  readOnly?: boolean;
  overrides?: Partial<BrowserChromeBarProps>;
}) {
  const [zoom, setZoom] = useState(100);
  const [appearance, setAppearance] = useState("System");
  return (
    <BrowserChromeBar
      url={page.url}
      favicon={siteIcon(page.site)}
      active
      canUseDesktop
      desktop
      remote={false}
      protectedPage={false}
      viewer={Boolean(readOnly)}
      locked={Boolean(readOnly)}
      loading={Boolean(page.loading)}
      drawer={false}
      device={false}
      annotating={false}
      devtools={false}
      zoom={zoom}
      setZoom={setZoom}
      appearance={appearance}
      setAppearance={setAppearance}
      back={ignore}
      navigate={url => browser.patch(page.id, { url })}
      reload={ignore}
      more={ignore}
      onClose={() => browser.close([page.id])}
      {...overrides}
    />
  );
}

function BrowserBody({
  browser,
  readOnly,
  strip,
  toolbar,
  toolbarProps,
  notices,
  children,
  overlay,
}: BrowserWindowProps) {
  const page = browser.active;
  useTabShortcuts(browser);
  useTopbarSlot({
    context: <BrowserUxTabStrip browser={browser} readOnly={readOnly} {...strip} />,
    toolbar:
      toolbar ??
      (page && page.site !== "start" ? (
        <PageToolbar
          key={page.id}
          page={page}
          browser={browser}
          readOnly={readOnly}
          overrides={toolbarProps}
        />
      ) : undefined),
  });
  return (
    <>
      {page?.loading ? (
        <Progress
          aria-label="Loading page"
          value={null}
          className="shrink-0 [&_[data-slot=progress-track]]:h-0.5"
        />
      ) : null}
      {notices}
      {children ??
        (page && page.site !== "start" ? (
          <div
            className={cn(
              "flex min-h-0 flex-1 flex-col transition-opacity duration-base",
              page.loading && "opacity-0"
            )}
          >
            <BrowserPageContent page={page} overlay={overlay} />
          </div>
        ) : (
          <BrowserStartPage {...startFixture("empty", readOnly)} focused={false} />
        ))}
    </>
  );
}
