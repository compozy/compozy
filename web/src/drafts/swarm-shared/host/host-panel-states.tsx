/**
 * Generic S3 panel host state surfaces (`_uiux.md` §S3, US-029 EC-3, US-032, US-033):
 * - `opening`: delayed-reveal skeleton preserving loaded header, tab, and Overview geometry.
 * - `timeout`: open request exceeded limit with Retry.
 * - `crashed`: last good content dimmed under one calm error line with Retry, rendered
 *   through `PanelFrame` so tab row geometry matches the loaded panel identically.
 * - `reconnecting`: recoverable gap with no error band; rendered through `PanelFrame` with
 *   exact loaded tab row geometry and active underline.
 * - `version-mismatch`: protocol major version mismatch (no Retry; cause + remedy in one type size).
 * - `missing-capability`: required host capability missing (no Retry; cause + remedy in one type size).
 */
import {
  Blocks,
  ClockAlert,
  RotateCcw,
  TriangleAlert,
  Unplug,
  type LucideIcon,
} from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Alert, AlertDescription, Button, Empty, MonoId, Spinner } from "@compozy/ui";

import { PanelFrame, type PanelFrameTab } from "../panel-frame";
import type { HostPanelStateKind } from "./host-model";
import { HostPanelOpeningSkeleton } from "./host-panel-state-blocks";

export interface HostPanelStateViewProps {
  kind: HostPanelStateKind;
  panelTitle: string;
  extensionName: string;
  panelIcon: LucideIcon;
  onClose?: () => void;
  onRetry?: () => void;
  /** Full loaded panel rendered for `loaded`, `unsupported-block`, `invalid-block`. */
  loadedPanel: ReactNode;
  /** Header, tabs, and body passed through `PanelFrame` for `crashed` and `reconnecting`. */
  panelHeader?: ReactNode;
  panelTabs?: readonly PanelFrameTab<string>[];
  activePanelTab?: string;
  onPanelTabChange?: (next: string) => void;
  panelBody?: ReactNode;
}

export function HostPanelStateView({
  kind,
  panelTitle,
  extensionName,
  panelIcon: PanelIcon,
  onClose,
  onRetry,
  loadedPanel,
  panelHeader,
  panelTabs,
  activePanelTab,
  onPanelTabChange,
  panelBody,
}: HostPanelStateViewProps) {
  if (kind === "opening") {
    return (
      <HostPanelOpeningSkeleton
        onClose={onClose}
        panelIcon={PanelIcon}
        panelTitle={panelTitle}
      />
    );
  }

  if (kind === "timeout") {
    return (
      <PanelFrame
        icon={<PanelIcon aria-hidden="true" className="size-4" />}
        onClose={onClose}
        title={panelTitle}
      >
        <Empty
          action={
            onRetry ? (
              <Button data-testid="host-panel-retry" onClick={onRetry} size="sm" variant="secondary">
                <RotateCcw aria-hidden="true" className="size-3.5" />
                Retry
              </Button>
            ) : undefined
          }
          className="px-6 py-10"
          description={`The ${extensionName} extension did not answer before the open time limit. Your session is unaffected.`}
          icon={ClockAlert}
          size="compact"
          title={`${panelTitle} panel timed out`}
        />
      </PanelFrame>
    );
  }

  if (kind === "version-mismatch") {
    return (
      <PanelFrame
        icon={<PanelIcon aria-hidden="true" className="size-4" />}
        onClose={onClose}
        title={panelTitle}
      >
        <Empty
          className="px-6 py-10"
          description={
            <>
              The {extensionName} extension uses a different major panel protocol version than this
              host supports.
              <br />
              Update CompozyOS or the {extensionName} extension so both share the same major
              protocol version.
            </>
          }
          icon={Unplug}
          nextSteps={
            <dl className="mt-1 grid w-full max-w-xs grid-cols-[1fr_auto] gap-x-4 gap-y-1.5 rounded-md border border-line bg-sunken px-3.5 py-2.5 text-left text-micro">
              <dt className="text-muted-foreground">Extension protocol</dt>
              <dd className="m-0 text-right">
                <MonoId value="v2.0" />
              </dd>
              <dt className="text-muted-foreground">Host protocol</dt>
              <dd className="m-0 text-right">
                <MonoId value="v1.4" />
              </dd>
            </dl>
          }
          size="compact"
          title="Panel protocol mismatch"
        />
      </PanelFrame>
    );
  }

  if (kind === "missing-capability") {
    return (
      <PanelFrame
        icon={<PanelIcon aria-hidden="true" className="size-4" />}
        onClose={onClose}
        title={panelTitle}
      >
        <Empty
          className="px-6 py-10"
          description={
            <>
              The {extensionName} extension requires a host capability that this version of
              CompozyOS does not provide yet.
              <br />
              Update CompozyOS or switch to a compatible version of the {extensionName} extension.
            </>
          }
          icon={Blocks}
          nextSteps={
            <dl className="mt-1 grid w-full max-w-xs grid-cols-[1fr_auto] gap-x-4 gap-y-1.5 rounded-md border border-line bg-sunken px-3.5 py-2.5 text-left text-micro">
              <dt className="text-muted-foreground">Required</dt>
              <dd className="m-0 text-right">
                <MonoId value="collection.stream" />
              </dd>
              <dt className="text-muted-foreground">Host supports</dt>
              <dd className="m-0 text-right">
                <MonoId value="resync, collection" />
              </dd>
            </dl>
          }
          size="compact"
          title="Missing host capability"
        />
      </PanelFrame>
    );
  }

  if (kind === "crashed") {
    return (
      <PanelFrame
        activeTab={activePanelTab}
        className="[&_[data-slot=tabs]]:pointer-events-none [&_[data-slot=tabs]]:opacity-45 [&_[data-slot=tabs]]:select-none"
        header={
          <div className="flex flex-col" data-testid="host-panel-crashed">
            <Alert
              className="shrink-0 rounded-none border-x-0 border-t-0 px-4 py-2.5"
              data-testid="host-panel-crash-band"
              role="alert"
              variant="destructive"
            >
              <TriangleAlert aria-hidden="true" className="size-4" />
              <div className="flex min-w-0 flex-1 items-start justify-between gap-3">
                <AlertDescription className="min-w-0 flex-1 text-micro leading-relaxed text-fg">
                  The {extensionName} extension stopped unexpectedly. Showing the last update; your
                  session keeps running.
                </AlertDescription>
                {onRetry ? (
                  <Button
                    className="shrink-0"
                    data-testid="host-panel-retry"
                    onClick={onRetry}
                    size="xs"
                    type="button"
                    variant="outline"
                  >
                    <RotateCcw aria-hidden="true" className="size-3" />
                    Retry
                  </Button>
                ) : null}
              </div>
            </Alert>
            <div
              aria-disabled="true"
              className="pointer-events-none opacity-45 select-none"
            >
              {panelHeader}
            </div>
          </div>
        }
        icon={<PanelIcon aria-hidden="true" className="size-4" />}
        onClose={onClose}
        onTabChange={onPanelTabChange}
        tabs={panelTabs}
        title={panelTitle}
      >
        <div
          aria-disabled="true"
          className="pointer-events-none opacity-45 select-none"
        >
          {panelBody}
        </div>
      </PanelFrame>
    );
  }

  if (kind === "reconnecting") {
    return (
      <PanelFrame
        activeTab={activePanelTab}
        header={panelHeader}
        icon={<PanelIcon aria-hidden="true" className="size-4" />}
        onClose={onClose}
        onTabChange={onPanelTabChange}
        tabs={panelTabs}
        title={panelTitle}
        titleAccessory={
          <span
            className="inline-flex items-center gap-1.5 text-micro text-subtle"
            data-testid="host-panel-reconnecting-cue"
            role="status"
          >
            <Spinner aria-hidden="true" className="size-3" />
            <span>Reconnecting</span>
          </span>
        }
      >
        <div className="flex flex-col" data-testid="host-panel-reconnecting">
          {panelBody}
        </div>
      </PanelFrame>
    );
  }

  return <>{loadedPanel}</>;
}
