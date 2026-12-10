// Transcript component cards (`_uiux.md` S1, S2). A tool-origin
// `data-compozy-component` part travels with its tool call: it draws under the
// tool row, never at the part's own position. A card is never hidden by a
// collapse (decision D1): when its call sits behind a summary line or a turn
// fold, the card stands below that line in call order and names its tool.
// A part with no tool call in the flow is its own row. Agent-origin parts
// belong to their `openui` fence and draw nothing here.

import {
  sessionComponentPart,
  type SessionComponentPart,
} from "@/systems/session/lib/component-part";
import type {
  SessionTimelineDataPart,
  SessionTimelinePart,
  SessionTimelineToolPart,
} from "@/systems/session/lib/session-timeline-parts";

import type {
  SessionComponentRow,
  SessionRow,
  SessionWorkComponents,
  SessionWorkRow,
} from "./session-timeline-rows";

export interface ComponentPartition {
  /** The flow without the cards a tool in that same flow now carries, and without fence parts. */
  flow: readonly SessionTimelinePart[];
  /** The removed tool-origin parts by tool call id, in arrival order. */
  components: SessionWorkComponents;
}

const NO_COMPONENTS: SessionWorkComponents = new Map();

function componentOf(part: SessionTimelinePart): SessionComponentPart | null {
  return part.kind === "data" ? sessionComponentPart(part.name, part.data) : null;
}

/** A tool-origin part this build can read: it draws a card, a notice, or a skeleton. */
export function toolComponentOf(part: SessionTimelineDataPart): SessionComponentPart | null {
  const component = componentOf(part);
  return component?.origin === "tool" ? component : null;
}

/**
 * Matches across the whole flow, not by adjacency: the card arrives after its call
 * settles, and text may stream in between. A removed part draws nothing at its own
 * position, so prose on either side stays one block.
 */
export function partitionComponentParts(parts: readonly SessionTimelinePart[]): ComponentPartition {
  const tools = new Map<string, SessionTimelineToolPart>();
  let found = false;
  for (const part of parts) {
    if (part.kind === "tool" && !tools.has(part.toolCallId)) tools.set(part.toolCallId, part);
    if (part.kind === "data" && componentOf(part)) found = true;
  }
  if (!found) return { flow: parts, components: NO_COMPONENTS };

  const flow: SessionTimelinePart[] = [];
  const components = new Map<string, SessionTimelineDataPart[]>();
  for (const part of parts) {
    const component = componentOf(part);
    if (part.kind !== "data" || !component) {
      flow.push(part);
      continue;
    }
    if (component.origin === "agent") continue;
    const tool = component.toolCallId ? tools.get(component.toolCallId) : undefined;
    if (!tool || (tool.turnId && part.turnId && tool.turnId !== part.turnId)) {
      flow.push(part);
      continue;
    }
    const held = components.get(tool.toolCallId);
    if (held) held.push(part);
    else components.set(tool.toolCallId, [part]);
  }
  return { flow, components: components.size > 0 ? components : NO_COMPONENTS };
}

/** One card row: standalone (no tool row above) or below a collapsed line (`toolName` set). */
export function componentRow(
  part: SessionTimelineDataPart,
  toolName?: string
): SessionComponentRow {
  const blockId = componentOf(part)?.blockId ?? part.id;
  return {
    kind: "component",
    id: `component:${blockId}`,
    turnId: part.turnId,
    timestamp: part.timestamp,
    part,
    ...(toolName ? { toolName } : {}),
  };
}

/** The work row's cards as rows of their own, in call order, each naming its tool. */
export function componentRowsFor(row: SessionWorkRow): SessionComponentRow[] {
  const rows: SessionComponentRow[] = [];
  if (!row.components) return rows;
  for (const entry of row.entries) {
    if (entry.kind !== "tool") continue;
    for (const part of row.components.get(entry.toolCallId) ?? []) {
      rows.push(componentRow(part, entry.toolName));
    }
  }
  return rows;
}

/** The row without its attached cards, for a body the cards already stand outside of. */
export function withoutComponents(row: SessionWorkRow): SessionWorkRow {
  return row.components ? { ...row, components: undefined } : row;
}

/**
 * Work rows carry the cards of their calls. A row that rests as a summary line
 * shows its cards below that line instead. The live-tool row shows only the
 * running line, so a card appears once its call stops running and lands in a work row.
 */
export function attachComponents(
  rows: SessionRow[],
  components: SessionWorkComponents
): SessionRow[] {
  if (components.size === 0) return rows;
  const attached: SessionRow[] = [];
  for (const row of rows) {
    if (row.kind !== "work") {
      attached.push(row);
      continue;
    }
    const own = new Map<string, readonly SessionTimelineDataPart[]>();
    for (const entry of row.entries) {
      const held = entry.kind === "tool" ? components.get(entry.toolCallId) : undefined;
      if (entry.kind === "tool" && held) own.set(entry.toolCallId, held);
    }
    if (own.size === 0) {
      attached.push(row);
      continue;
    }
    const carrying: SessionWorkRow = { ...row, components: own };
    if (row.summary) attached.push(row, ...componentRowsFor(carrying));
    else attached.push(carrying);
  }
  return attached;
}

/** Card lines a work row draws under its tool rows. */
export function componentCount(components: SessionWorkComponents | undefined): number {
  let count = 0;
  for (const held of components?.values() ?? []) count += held.length;
  return count;
}
