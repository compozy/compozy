import { Topbar, TopbarSlotProvider, useTopbarSlot } from "@compozy/ui";
import { Globe } from "@compozy/ui/icons";
import { BrowserAllTabs } from "../components/browser-all-tabs";
import { BrowserTabStrip } from "../components/browser-tab-strip";
import { browserWindowHead } from "../lib/browser-window-head";
import type { BrowserTabsFixture } from "./browser-tabs";
import { usePreviewTabs } from "./use-preview-tabs";

function Strip({ fixture, viewer }: { fixture: BrowserTabsFixture; viewer?: boolean }) {
  const browser = usePreviewTabs(fixture);
  const { tabs, activeId, collapsed, closed } = browser;
  const readOnly = viewer || fixture.readOnly;
  useTopbarSlot({
    context: (
      <BrowserTabStrip
        tabs={tabs}
        activeId={activeId}
        collapsed={collapsed}
        readOnly={readOnly}
        newTabKeys="⌘T"
        onSelect={browser.select}
        onClose={browser.close}
        onMute={browser.mute}
        onMove={browser.move}
        onToggleGroup={browser.toggleGroup}
        onNewTab={browser.showStart}
        onFocusAddress={browser.showStart}
        allTabs={
          <BrowserAllTabs
            tabs={tabs}
            closed={closed}
            activeId={activeId}
            readOnly={readOnly}
            defaultOpen={fixture.listOpen}
            onSelect={browser.select}
            onClose={browser.close}
            onReopen={browser.reopen}
          />
        }
      />
    ),
  });
  return null;
}

/** The head of a Browser window with a live strip, for prototypes and stories. */
export function BrowserWindowPreview(props: { fixture: BrowserTabsFixture; viewer?: boolean }) {
  return (
    <TopbarSlotProvider>
      <section className="@container/browser flex h-160 w-full flex-col bg-canvas">
        <Topbar glyph={<Globe />} title="Browser" className={browserWindowHead} />
        <Strip {...props} />
      </section>
    </TopbarSlotProvider>
  );
}
