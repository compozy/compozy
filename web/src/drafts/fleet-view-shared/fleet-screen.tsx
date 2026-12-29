/**
 * The Computers map inside the app: the shell, the Sessions window, the map in one place style and
 * the session panel. One prototype state sets the data and what is open at the start.
 */
import { useState } from "react";

import { cn } from "@compozy/ui";

import { FleetShell } from "./chrome/fleet-shell";
import { usePhone } from "./chrome/hooks/use-phone";
import { FleetFailed, FleetLoading } from "./chrome/fleet-notice";
import { FleetWindow } from "./chrome/fleet-window";
import { SessionPanel } from "./chrome/session-panel";
import { SplitNeighbor } from "./chrome/split-neighbor";
import { StylePicker } from "./chrome/style-picker";
import { useFleetData } from "./chrome/hooks/use-fleet-data";
import type { FleetSnapshot, PlaceStyleId } from "./contract";
import { fleetScenario, type FleetStateId } from "./data/scenarios";
import { DAY_FOCUS_LEADER_ID, DAY_NEEDS_YOU_ID } from "./data/day";
import { needsYou, sessionById } from "./data/selectors";
import { FleetMap } from "./fleet-map";
import type { StagedPlaceStyle } from "./stage/stage-options";
import { placeStyle } from "./styles";

/** The states of the plan, and the one that shows a map that did not load. */
export type FleetScreenState = FleetStateId | "failed";

const FAILED: FleetSnapshot = { computers: [], sessions: [], messages: [], status: "failed" };

const snapshotOf = (state: FleetScreenState): FleetSnapshot =>
  state === "failed" ? FAILED : fleetScenario(state);

export interface FleetScreenProps {
  /** The style at the start. The picker changes it. */
  style: StagedPlaceStyle;
  state: FleetScreenState;
}

export function FleetScreen({ style, state }: FleetScreenProps) {
  // A state is a new screen. Nothing of the last one stays.
  return <Screen key={`${style.id}:${state}`} state={state} style={style} />;
}

function Screen({ style: initial, state }: FleetScreenProps) {
  const phone = usePhone();
  const narrow = state === "narrow" || phone;
  const [base, setBase] = useState(() => snapshotOf(state));
  const data = useFleetData(base);
  const { snapshot } = data;
  const [styleId, setStyleId] = useState<PlaceStyleId>(initial.id);
  const style = styleId === initial.id ? initial : placeStyle(styleId);
  const [selectedId, setSelectedId] = useState<string | null>(
    state === "needs-you-open" ? DAY_NEEDS_YOU_ID : null
  );
  const selected = selectedId ? sessionById(snapshot, selectedId) : null;

  const window = (
    <FleetWindow
      actions={
        <StylePicker
          defaultOpen={state === "style-picker"}
          iconOnly={narrow}
          onChange={setStyleId}
          value={styleId}
        />
      }
      className={cn(state === "narrow" && !phone ? "w-[620px] flex-none" : "min-w-0 flex-1")}
      narrow={narrow}
    >
      {snapshot.status === "ready" ? null : (
        <div className="absolute inset-0" data-slot="fleet-backdrop">
          <style.Backdrop />
        </div>
      )}
      {snapshot.status === "loading" ? <FleetLoading /> : null}
      {snapshot.status === "failed" ? (
        <FleetFailed onRetry={() => setBase(fleetScenario("day"))} />
      ) : null}
      {snapshot.status === "ready" ? (
        <FleetMap
          litRootId={state === "family-focus" ? DAY_FOCUS_LEADER_ID : null}
          onAnswer={data.answer}
          onNewSession={() => setSelectedId(data.startSession())}
          onReconnect={data.reconnect}
          onSelect={setSelectedId}
          phone={phone}
          selectedId={selectedId}
          snapshot={snapshot}
          style={style}
        />
      ) : null}
      {selected ? (
        <div
          className={cn(
            narrow
              ? "absolute inset-0 z-2"
              : "w-[clamp(340px,30%,440px)] shrink-0 border-l border-line"
          )}
        >
          <SessionPanel
            answer={data.answers.get(selected.id) ?? null}
            onAnswer={data.answer}
            onClose={() => setSelectedId(null)}
            onOpen={setSelectedId}
            onResume={data.resume}
            session={selected}
            snapshot={snapshot}
          />
        </div>
      ) : null}
    </FleetWindow>
  );

  return (
    <FleetShell needsYou={needsYou(snapshot).length} splitTab={state === "narrow"}>
      {state === "narrow" && !phone ? <SplitNeighbor /> : null}
      {window}
    </FleetShell>
  );
}
