import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { memoryViewFixture } from "../../mocks/editor-fixtures";
import { primaryAgentFixture } from "../../mocks/fixtures";
import { AgentMemoryView } from "./memory-view";

export const meta = definePrototype({
  title: "Agent memory",
  route: "/agents/ops-assistant/memory",
  states: [
    { id: "learned", label: "Learned notes" },
    { id: "empty", label: "No notes" },
    { id: "missing", label: "Deleted source session" },
    { id: "archive", label: "Archived notes" },
    { id: "empty-archive", label: "Empty archive" },
    { id: "index", label: "Search index unavailable" },
    { id: "no-changes", label: "No recorded changes" },
    { id: "changes-loading", label: "Changes loading" },
    { id: "changes-failed", label: "Changes failed to load" },
  ],
});

export default function Prototype({ state }: PrototypeProps) {
  return (
    <AgentMemoryView agent={primaryAgentFixture} model={memoryViewFixture(state)} state="idle" />
  );
}
