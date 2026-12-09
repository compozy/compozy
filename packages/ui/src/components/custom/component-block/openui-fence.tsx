/**
 * `OpenUIFence`: renders an agent-authored `openui` fence as a `ComponentBlock`. Built-in nodes
 * render while the fence streams. Each extension node renders its persisted snapshot, or resolves
 * once through the host and shows a hairline skeleton meanwhile. A fence that does not parse
 * falls back to the standard code block. Runtime features (`Query`, `$state`, `@` steps) stay
 * inert: only the parser of `@openuidev/lang-core` runs.
 */
import type { ReactNode } from "react";

import { CodeBlock } from "../code-block";
import { BlockSlotsContext, BlockSourcesContext } from "./block-context";
import { ComponentBlock } from "./component-block";
import { BlockNodeView, NestedCardSection } from "./component-block-node";
import {
  ComponentBlockLimitNotice,
  ComponentBlockLoading,
  ComponentBlockNotice,
} from "./component-block-states";
import { findSources } from "./component-block-tree";
import { useOpenUIFence } from "./hooks/use-openui-fence";
import type { OpenUISlotState } from "./openui/model";
import { slotOutcome } from "./openui/outcome";
import type { ResolveEntry } from "./openui/resolve-store";
import type { OpenUIFenceHost } from "./openui/types";
import type { ComponentProvenance, TranscriptBlock } from "./types";

export interface OpenUIFenceProps {
  /** The fence body, without the backtick lines. */
  code: string;
  host: OpenUIFenceHost;
  /** Zero-based index of the fence among the `openui` fences of the message. */
  fenceIndex?: number;
  /** `false` while the fence text can still grow. */
  complete?: boolean;
  className?: string;
}

/** An extension render inside the fence card: a hairline section, never a second card. */
function NestedExtensionBlock({
  block,
  provenance,
}: {
  block: TranscriptBlock;
  provenance?: ComponentProvenance;
}) {
  const root = block.root;
  return (
    <BlockSourcesContext value={findSources(root)}>
      {root.type === "card" ? (
        <NestedCardSection node={root} path="nested" provenance={provenance} />
      ) : (
        <section
          className="flex min-w-0 flex-col gap-3 border-t border-line-soft pt-3.5"
          data-slot="component-block-nested-card"
        >
          <BlockNodeView node={root} path="nested" />
        </section>
      )}
    </BlockSourcesContext>
  );
}

interface SlotProps {
  state: OpenUISlotState | undefined;
  results: ReadonlyMap<string, ResolveEntry>;
  host: OpenUIFenceHost;
  /** `false` when the extension node is the fence root and renders as its own card. */
  nested: boolean;
  className?: string;
}

function OpenUISlot({ state, results, host, nested, className }: SlotProps) {
  const outcome = slotOutcome(state, results);
  switch (outcome.kind) {
    case "loading":
      return (
        <ComponentBlockLoading
          className={className}
          label={`Loading ${outcome.title}`}
          nested={nested}
          provenance={host.provenance?.(outcome.componentId, null)}
        />
      );
    case "block": {
      const provenance = host.provenance?.(outcome.componentId, outcome.block);
      if (nested) return <NestedExtensionBlock block={outcome.block} provenance={provenance} />;
      return (
        <ComponentBlock
          availableActionKinds={host.availableActionKinds}
          block={outcome.block}
          className={className}
          onAction={host.onAction}
          provenance={provenance}
        />
      );
    }
    case "notice":
      return (
        <ComponentBlockNotice
          className={className}
          code={outcome.code}
          inline={nested}
          title={outcome.title}
        />
      );
    case "limit":
      return <ComponentBlockLimitNotice className={className} />;
    default:
      return null;
  }
}

/** The host content of each slot node in the fence card. */
function fenceSlots(
  slots: ReadonlyMap<string, OpenUISlotState>,
  results: ReadonlyMap<string, ResolveEntry>,
  host: OpenUIFenceHost
): ReadonlyMap<string, ReactNode> {
  const content = new Map<string, ReactNode>();
  for (const [key, state] of slots) {
    content.set(key, <OpenUISlot host={host} nested results={results} state={state} />);
  }
  return content;
}

export function OpenUIFence({
  code,
  host,
  fenceIndex = 0,
  complete = true,
  className,
}: OpenUIFenceProps) {
  const { model, results } = useOpenUIFence(code, fenceIndex, complete, host);
  if (model.kind === "loading") {
    return <ComponentBlockLoading className={className} label="Loading component" />;
  }
  if (model.kind === "code") {
    return (
      <CodeBlock
        caption="openui"
        className={className}
        code={code}
        copyable
        density="compact"
        language="openui"
      />
    );
  }
  if (model.rootSlot) {
    return (
      <OpenUISlot
        className={className}
        host={host}
        nested={false}
        results={results}
        state={model.slots.get(model.rootSlot)}
      />
    );
  }
  return (
    <BlockSlotsContext value={fenceSlots(model.slots, results, host)}>
      <ComponentBlock
        availableActionKinds={host.availableActionKinds}
        block={{ block: "v1", root: model.root }}
        className={className}
        onAction={host.onAction}
      />
    </BlockSlotsContext>
  );
}
