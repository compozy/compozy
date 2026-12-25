import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * `OpenUIFence`: renders an agent-authored `openui` fence as a `ComponentBlock`. Built-in nodes
 * render while the fence streams. Each extension node renders its persisted snapshot, or resolves
 * once through the host and shows a hairline skeleton meanwhile. A fence that does not parse
 * falls back to the standard code block. Runtime features (`Query`, `$state`, `@` steps) stay
 * inert: only the parser of `@openuidev/lang-core` runs.
 */
import type { ReactNode } from "react";

import { CodeBlock } from "../code-block";
import {
  BlockActionsContext,
  blockActionsValue,
  BlockSlotsContext,
  BlockSourcesContext,
} from "./block-context";
import { ComponentBlock, ComponentBlockView } from "./component-block";
import { ComponentBlockBoundary } from "./component-block-boundary";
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
import type { OpenUIBlockView, OpenUIFenceHost } from "./openui/types";
import type {
  ComponentBlockActionProps,
  ComponentLiveState,
  ComponentProvenance,
  TranscriptBlock,
} from "./types";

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

const NO_ACTIONS: ComponentBlockActionProps = {};
const LIVE_NONE: ComponentLiveState = { status: "none" };

/**
 * Renders one block with the host's action wiring, or with renderer-only actions. A `live`
 * extension render shows the current frame the host passes in `view`.
 */
function WithBlockActions({
  host,
  blockId,
  block,
  componentId,
  live = false,
  children,
}: {
  host: OpenUIFenceHost;
  blockId: string | null;
  block: TranscriptBlock;
  componentId?: string;
  live?: boolean;
  children: (actions: ComponentBlockActionProps, view: OpenUIBlockView) => ReactNode;
}) {
  if (!host.ActionScope) return children(NO_ACTIONS, { block, live: LIVE_NONE });
  return (
    <host.ActionScope
      block={block}
      blockId={blockId}
      {...(componentId ? { componentId } : {})}
      {...(live ? { live } : {})}
    >
      {children}
    </host.ActionScope>
  );
}

/** An extension render inside the fence card: a hairline section, never a second card. */
function NestedExtensionBlock({
  block,
  provenance,
  actions,
}: {
  block: TranscriptBlock;
  provenance?: ComponentProvenance;
  actions: ComponentBlockActionProps;
}) {
  const root = block.root;
  const actionsValue = blockActionsValue(actions, provenance?.status ?? "active");
  return (
    <BlockActionsContext value={actionsValue}>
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
    </BlockActionsContext>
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
  const locale = useLocale();
  const outcome = slotOutcome(state, results);
  switch (outcome.kind) {
    case "loading":
      return (
        <ComponentBlockLoading
          className={className}
          label={m.ui_content_loading({ title: outcome.title }, { locale })}
          nested={nested}
          provenance={host.provenance?.(outcome.componentId, null)}
        />
      );
    case "block": {
      const provenance = host.provenance?.(outcome.componentId, outcome.block);
      return (
        <WithBlockActions
          block={outcome.block}
          blockId={outcome.blockId ?? null}
          componentId={outcome.componentId}
          host={host}
          live={outcome.live === true && outcome.blockId !== undefined}
        >
          {(actions, view) =>
            nested ? (
              <ComponentBlockBoundary resetKey={view.block}>
                <NestedExtensionBlock
                  actions={actions}
                  block={view.block}
                  provenance={provenance}
                />
              </ComponentBlockBoundary>
            ) : (
              <ComponentBlock
                {...actions}
                block={view.block}
                className={className}
                live={view.live}
                provenance={provenance}
              />
            )
          }
        </WithBlockActions>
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

function FenceSource({ code, className }: Pick<OpenUIFenceProps, "code" | "className">) {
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

export function OpenUIFence(props: OpenUIFenceProps) {
  return (
    <ComponentBlockBoundary
      fallback={<FenceSource className={props.className} code={props.code} />}
      resetKey={props.code}
    >
      <OpenUIFenceView {...props} />
    </ComponentBlockBoundary>
  );
}

function OpenUIFenceView({
  code,
  host,
  fenceIndex = 0,
  complete = true,
  className,
}: OpenUIFenceProps) {
  const locale = useLocale();
  const { model, results } = useOpenUIFence(code, fenceIndex, complete, host);
  if (model.kind === "loading") {
    return (
      <ComponentBlockLoading
        className={className}
        label={m.ui_content_loading_component({}, { locale })}
      />
    );
  }
  if (model.kind === "code") {
    return <FenceSource className={className} code={code} />;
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
  const block: TranscriptBlock = { block: "v1", root: model.root };
  return (
    <BlockSlotsContext value={fenceSlots(model.slots, results, host)}>
      <WithBlockActions block={block} blockId={null} host={host}>
        {actions => <ComponentBlockView {...actions} block={block} className={className} />}
      </WithBlockActions>
    </BlockSlotsContext>
  );
}
