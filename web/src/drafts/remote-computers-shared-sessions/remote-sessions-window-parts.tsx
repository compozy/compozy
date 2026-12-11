import { RefreshCw, Sparkles, TriangleAlert, WifiOff } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button, Spinner, StateGlyph } from "@compozy/ui";

import type { TranscriptTurnFixture } from "@/systems/computers/mocks/remote-computers-fixtures-sessions";

import {
  AgentTurn,
  TranscriptColumn,
  UserTurn,
  WorkingLine,
} from "../always-on-agents-shared/transcript";

export function RemoteSessionComposerBanner({
  computerName,
  isOffline,
  entitlementPaused,
  reconnecting,
  onReconnect,
}: {
  computerName: string;
  isOffline: boolean;
  entitlementPaused: boolean;
  reconnecting: boolean;
  onReconnect: () => void;
}) {
  if (isOffline) {
    return (
      <div
        className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-warning/25 bg-warning-tint px-3 py-1.5 text-small-body"
        data-testid="remote-offline-composer-banner"
        role="status"
      >
        <span className="flex min-w-0 items-center gap-2 text-fg-2">
          <WifiOff aria-hidden="true" className="size-3.5 shrink-0 text-warning" />
          <span className="truncate">
            <span className="font-medium text-fg">{computerName} is offline.</span> Showing the last
            messages loaded in this session.
          </span>
        </span>
        <Button
          className="shrink-0"
          disabled={reconnecting}
          onClick={onReconnect}
          size="xs"
          type="button"
          variant="secondary"
        >
          {reconnecting ? (
            <Spinner aria-hidden="true" data-icon="inline-start" />
          ) : (
            <RefreshCw aria-hidden="true" data-icon="inline-start" />
          )}
          {reconnecting ? "Reconnecting…" : "Reconnect"}
        </Button>
      </div>
    );
  }
  if (!entitlementPaused) return null;
  return (
    <div
      className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-line bg-surface-2 px-3 py-1.5 text-small-body"
      data-testid="remote-entitlement-paused-banner"
      role="status"
    >
      <span className="flex min-w-0 items-center gap-2 text-fg-2">
        <TriangleAlert aria-hidden="true" className="size-3.5 shrink-0 text-warning" />
        <span className="truncate">
          <span className="font-medium text-fg">Remote access paused:</span> your Pro plan ended.
          Running agents on {computerName} keep running.
        </span>
      </span>
      <Button className="shrink-0" size="xs" type="button" variant="default">
        <Sparkles aria-hidden="true" data-icon="inline-start" />
        Upgrade
      </Button>
    </div>
  );
}

export function RemoteSessionTranscript({
  transcript,
  workingLabel,
}: {
  transcript: readonly TranscriptTurnFixture[];
  workingLabel: string | null;
}) {
  return (
    <TranscriptColumn>
      {transcript.map(turn =>
        turn.role === "user" ? (
          <UserTurn key={turn.id}>{turn.text}</UserTurn>
        ) : (
          <div className="flex flex-col gap-2.5" key={turn.id}>
            {turn.toolLine && (
              <div className="inline-flex w-fit items-center gap-2 rounded-md border border-line-soft bg-sunken px-3 py-1.5 font-mono text-eyebrow text-muted-foreground">
                <StateGlyph size="sm" state="done" />
                <span>{turn.toolLine}</span>
              </div>
            )}
            <AgentTurn>{turn.text}</AgentTurn>
          </div>
        )
      )}
      {workingLabel && <WorkingLine who={workingLabel} />}
    </TranscriptColumn>
  );
}

export function RemoteSessionsRail({
  drawer,
  open,
  onClose,
  children,
}: {
  drawer: boolean;
  open: boolean;
  onClose: () => void;
  children: ReactNode;
}) {
  if (!open) return null;
  if (!drawer) return children;
  return (
    <>
      <button
        aria-label="Close sessions drawer"
        className="absolute inset-0 z-20 bg-overlay/50"
        onClick={onClose}
        type="button"
      />
      <div className="absolute inset-y-0 left-0 z-30 max-w-[min(20rem,88vw)] border-r border-line shadow-floating">
        {children}
      </div>
    </>
  );
}
