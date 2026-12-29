/** Every session on every computer, with the computers as small open offices. */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { FleetScreen, type FleetScreenState } from "../fleet-view-shared/fleet-screen";
import { placeStyle } from "../fleet-view-shared/offices/style";

export const meta = definePrototype({
  title: "Computers · Offices",
  spec: "fleet-view",
  surface: "Sessions Map",
  route: "/sessions",
  states: [
    { id: "day", label: "A normal day: four computers, one question" },
    { id: "needs-you-open", label: "The session that asks, open beside the map" },
    { id: "family-focus", label: "One family lit" },
    { id: "busy", label: "Busy: many families" },
    { id: "extreme", label: "420 sessions" },
    { id: "one-computer", label: "One computer" },
    { id: "empty", label: "No sessions" },
    { id: "loading", label: "Loading" },
    { id: "failed", label: "The map did not load" },
    { id: "always-on", label: "Always-on agents: a team of nine" },
    { id: "always-on-many", label: "Always-on agents: 24, most at rest" },
    { id: "computer-problems", label: "Computers with problems" },
    { id: "many-need-you", label: "Many sessions need you" },
    { id: "big-family", label: "One leader with many children" },
    { id: "no-families", label: "No families" },
    { id: "long-text", label: "Long names" },
    { id: "many-messages", label: "Many messages between computers" },
    { id: "lost-parent", label: "Started from another session" },
    { id: "narrow", label: "A 620 px tab" },
    { id: "style-picker", label: "Style menu open" },
  ],
});

export default function FleetViewOffices({ state }: PrototypeProps) {
  return <FleetScreen state={state as FleetScreenState} style={placeStyle} />;
}
