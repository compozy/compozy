/** One head for each agent in all places of the app, its body on the map, and the chooser of both. */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import type { AgentLook } from "../agent-avatars-shared/contract";
import { BodiesSheet } from "./bodies-sheet";
import { CreatePage } from "./create-page";
import { EditPage } from "./edit-page";
import { EverywhereSheet } from "./everywhere";
import { IconOnlySheet } from "./icon-only";
import { LibrarySheet } from "./library-sheet";

export const meta = definePrototype({
  title: "Agent avatars",
  spec: "fleet-view",
  surface: "Agent avatars",
  route: "/agents",
  states: [
    { id: "create", label: "A new agent, the chooser open" },
    { id: "edit", label: "An agent with a blob" },
    { id: "body", label: "The chooser at the body" },
    { id: "icon", label: "Icon or emoji" },
    { id: "phone", label: "The chooser on a phone" },
    { id: "everywhere", label: "One face in all places" },
    { id: "icon-only", label: "Only the marks: agents and sessions" },
    { id: "library", label: "All characters" },
    { id: "bodies", label: "All bodies" },
  ],
});

const ICON: AgentLook = { avatar: "icon", icon: "rocket", color: "#c26ad6" };
const DOCS = { name: "Docs Keeper", description: "Keeps the guides true to what shipped" };

export default function AgentAvatars({ state }: PrototypeProps) {
  switch (state) {
    case "edit":
      return <EditPage key={state} />;
    case "body":
      return <CreatePage initialOpen initial={DOCS} key={state} part="body" />;
    case "icon":
      return <CreatePage initialOpen initial={DOCS} initialLook={ICON} key={state} />;
    case "everywhere":
      return <EverywhereSheet />;
    case "icon-only":
      return <IconOnlySheet />;
    case "bodies":
      return <BodiesSheet />;
    case "library":
      return <LibrarySheet />;
    default:
      return <CreatePage initialOpen initial={DOCS} key={state} />;
  }
}
