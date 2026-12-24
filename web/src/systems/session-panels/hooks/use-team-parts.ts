import { useSelector, useStore } from "@xstate/store-react";
import { useEffect, useEffectEvent } from "react";

import type { PartSlot } from "../lib/team-run/parts";
import { PANEL_PART_HANDLER } from "../lib/team-run/to-team-run";
import { teamPartsLogic, type TeamPartsStore } from "../stores/team-parts-store";
import type { PanelTree } from "../types";

/** Without an answer in this time, the view offers "Try again". A later answer still counts. */
const PART_TIMEOUT_MS = 10_000;

type SendEvent = (handler: string, args: readonly unknown[]) => Promise<boolean>;

export interface UseTeamPartsInput {
  /** The live view session. It is absent while the panel connects again. */
  view: string | undefined;
  tree: PanelTree;
  send: SendEvent;
}

/** Sends the request of one place in the tree, and waits for its answer. */
function usePartRequest(store: TeamPartsStore, slot: PartSlot, send: SendEvent) {
  const request = useSelector(store, snapshot => snapshot.context.active[slot]);
  const sendPart = useEffectEvent(send);

  useEffect(() => {
    if (!request) return undefined;
    const { id, ref, cursor } = request;
    const fail = () => store.trigger.requestFailed({ id });
    const timer = window.setTimeout(fail, PART_TIMEOUT_MS);
    void sendPart(PANEL_PART_HANDLER, [cursor ? { ref, cursor } : { ref }]).then(sent => {
      if (!sent) fail();
    });
    return () => window.clearTimeout(timer);
  }, [store, request]);
}

/** The parts client of one open team panel. The views read it with `useTeamPart`. */
export function useTeamParts({ view, tree, send }: UseTeamPartsInput): TeamPartsStore {
  const store = useStore(teamPartsLogic, undefined);
  const released = useSelector(store, snapshot => snapshot.context.released);
  const { detail, part } = tree;

  useEffect(() => {
    store.trigger.connected({ view });
  }, [store, view]);

  useEffect(() => {
    store.trigger.treeArrived({ detail, part });
  }, [store, detail, part]);

  const sendRelease = useEffectEvent((ref: string) => {
    void send(PANEL_PART_HANDLER, [{ ref, close: true }]);
  });
  useEffect(() => {
    if (!released) return;
    sendRelease(released);
    store.trigger.releaseSent({ ref: released });
  }, [store, released]);

  usePartRequest(store, "detail", send);
  usePartRequest(store, "part", send);
  return store;
}
