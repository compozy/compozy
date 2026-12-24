import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { DELIVERED_RUN } from "../../../mocks/team-run/results";
import { removeMember, stopTurn } from "../../../mocks/team-run/member-details";
import { STOPPED_RUN, WORKING_RUN } from "../../../mocks/team-run/runs";
import { CLOSED_RUN } from "../../../mocks/team-run/closed-run";
import { MemberScene, type MemberSceneProps } from "../../../mocks/team-run/member-scene";

export const meta = definePrototype({
  title: "Team member",
  spec: "swarm-ui",
  surface: "Session panel",
  route: "/sessions/$id",
  states: [
    { id: "member", label: "A member that works" },
    { id: "member-loading", label: "The member opens and its story loads" },
    { id: "member-waiting", label: "A member that waits for another member" },
    { id: "member-question", label: "A member that needs you" },
    { id: "member-stopped", label: "A member that stopped" },
    { id: "member-finished", label: "A member that finished and left" },
    { id: "member-closed", label: "A member that left without a report" },
    { id: "member-ended", label: "A member after the swarm ended" },
    { id: "member-menu", label: "The menu of the member is open" },
    { id: "member-stop-turn", label: "You ask to stop the turn" },
    { id: "member-remove", label: "You ask to remove the member" },
    { id: "member-remove-failed", label: "The member was not removed" },
    { id: "member-narrow", label: "Panel at its smallest width, 360 px" },
    { id: "member-wide", label: "Wide panel: a member in two columns" },
  ],
});

const BASE: MemberSceneProps = { run: WORKING_RUN, name: "s1-stream" };

const PRESETS: Record<string, MemberSceneProps> = {
  member: BASE,
  "member-loading": { ...BASE, loading: true },
  "member-waiting": { ...BASE, name: "s5-window" },
  "member-question": { ...BASE, name: "s2-native" },
  "member-stopped": { run: STOPPED_RUN, name: "s4-media-journal" },
  "member-finished": { ...BASE, name: "s3-contracts" },
  "member-closed": { run: CLOSED_RUN, name: "s3-contracts" },
  "member-ended": { run: DELIVERED_RUN, name: "s1-stream" },
  "member-menu": { ...BASE, menuOpen: true },
  "member-stop-turn": { ...BASE, actions: { confirming: stopTurn(BASE.name) } },
  "member-remove": { ...BASE, actions: { confirming: removeMember(BASE.name) } },
  "member-remove-failed": {
    ...BASE,
    actions: { failed: { actionId: removeMember(BASE.name).id, message: "The action failed." } },
  },
  "member-narrow": { ...BASE, width: 360 },
  "member-wide": { ...BASE, width: 1090 },
};

export default function MemberViewPrototype({ state }: PrototypeProps) {
  return <MemberScene key={state} {...(PRESETS[state] ?? BASE)} />;
}
