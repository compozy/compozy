import { useBrowserCertificateTrust } from "../hooks/use-browser-certificate-trust";
import type { BrowserWindowOptions, BrowserWindowState } from "../hooks/use-browser-window";
import { canUseThisComputer } from "../lib/browser-page-status";
import type { BrowserTab } from "../types";
import { BrowserViewportState } from "./browser-viewport-state";

/** Covers a page that did not load, or that waits for its local server. */
export function BrowserPageFailure({
  app,
  tab,
  view,
  code,
}: {
  app: BrowserWindowOptions;
  tab: BrowserTab;
  view: BrowserWindowState;
  code: string;
}) {
  const { chrome } = view;
  const trust = useBrowserCertificateTrust(app, tab);
  const decides = !app.readOnly;
  const waiting = tab.waiting_for_server;
  if (waiting)
    return (
      <div role="status" className="absolute inset-0 z-20 bg-sunken">
        <BrowserViewportState
          state="waiting"
          address={waiting.address}
          onStop={decides ? chrome.stop : undefined}
          pending={view.locked}
        />
      </div>
    );
  return (
    <div role="alert" className="absolute inset-0 z-20 bg-sunken">
      <BrowserViewportState
        state="failed"
        loadCode={code}
        onRetry={decides ? view.retryNavigation : undefined}
        onBack={decides ? chrome.back : undefined}
        pending={view.locked}
        certificate={{
          certificate: tab.load_error?.certificate,
          onTrust: decides ? trust.trust : undefined,
          onThisComputer: canUseThisComputer(chrome, tab.runtime_reason)
            ? () => chrome.more("switch")
            : undefined,
          pending: trust.pending || view.locked || view.profileAction.isPending,
          error: trust.error,
        }}
      />
    </div>
  );
}
