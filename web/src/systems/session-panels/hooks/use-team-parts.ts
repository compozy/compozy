import { useSelector, useStore } from "@xstate/store-react";
import { useEffect, useEffectEvent } from "react";

import { panelReconnectDelay } from "../lib/panel-session";
import type { PartSlot } from "../lib/team-run/parts";
import { PANEL_PART_HANDLER } from "../lib/team-run/to-team-run";
import { teamPartsLogic, type TeamPartsStore } from "../stores/team-parts-store";
import type { PanelTree } from "../types";
import type { SendPanelEvent } from "./use-panel-connection";

/** Without an answer in this time, the view offers "Try again". A later answer still counts. */
const PART_TIMEOUT_MS = 10_000;

export interface UseTeamPartsInput {
  /** The live view session. It is absent while the panel connects again. */
  view: string | undefined;
  tree: PanelTree;
  send: SendPanelEvent;
}

/** Sends the request of one place in the tree, and waits for its answer. */
function usePartRequest(store: TeamPartsStore, slot: PartSlot, send: SendPanelEvent) {
  const request = useSelector(store, snapshot => snapshot.context.active[slot]);
  const sendPart = useEffectEvent(send);

  useEffect(() => {
    if (!request) return undefined;
    const { id, ref, cursor } = request;
    const fail = () => store.trigger.requestFailed({ id });
    const timer = window.setTimeout(fail, PART_TIMEOUT_MS);
    void sendPart(PANEL_PART_HANDLER, [cursor ? { ref, cursor } : { ref }], slot).then(sent => {
      if (!sent) fail();
    });
    return () => window.clearTimeout(timer);
  }, [store, slot, request]);
}

/** Sends the close of a member again until the program has it, or until another member opens. */
function usePartRelease(store: TeamPartsStore, view: string | undefined, send: SendPanelEvent) {
  const release = useSelector(store, snapshot => snapshot.context.release);
  const sendPart = useEffectEvent(send);

  useEffect(() => {
    if (!release || !view) return undefined;
    let disposed = false;
    let retry: number | undefined;
    const close = async (attempt: number) => {
      const args = [{ ref: release.ref, close: true }];
      const admitted = await sendPart(PANEL_PART_HANDLER, args, "detail");
      if (disposed) return;
      if (admitted) store.trigger.releaseAdmitted({ release });
      else retry = window.setTimeout(() => void close(attempt + 1), panelReconnectDelay(attempt));
    };
    void close(0);
    return () => {
      disposed = true;
      window.clearTimeout(retry);
    };
  }, [store, view, release]);
}

/** The parts client of one open team panel. The views read it with `useTeamPart`. */
export function useTeamParts({ view, tree, send }: UseTeamPartsInput): TeamPartsStore {
  const store = useStore(teamPartsLogic, undefined);
  const { detail, part } = tree;

  useEffect(() => {
    store.trigger.connected({ view });
  }, [store, view]);

  useEffect(() => {
    store.trigger.treeArrived({ detail, part });
  }, [store, detail, part]);

  usePartRequest(store, "detail", send);
  usePartRequest(store, "part", send);
  usePartRelease(store, view, send);
  return store;
}
