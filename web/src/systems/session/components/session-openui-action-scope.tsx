import type { ComponentLiveState, OpenUIActionScopeProps, TranscriptBlock } from "@compozy/ui";

import { useComponentLiveBlock } from "../hooks/use-component-live-block";
import { useSessionComponentTitle } from "../hooks/use-session-component-title";
import { ComponentBlockActionScope } from "./component-block-action-scope";

const LIVE_NONE: ComponentLiveState = { status: "none" };

interface LiveOpenUIActionScopeProps {
  blockId: string;
  block: TranscriptBlock;
  title: string | undefined;
  children: OpenUIActionScopeProps["children"];
}

/**
 * A live extension render of an agent fence: the same live session lifecycle as a tool card.
 * While the render is visible and holds a live slot, it shows each frame, and its actions
 * address the current frame.
 */
function LiveOpenUIActionScope({ blockId, block, title, children }: LiveOpenUIActionScopeProps) {
  const live = useComponentLiveBlock({ blockId, block, live: true });
  return (
    <div ref={live.ref} className="min-w-0" data-block-id={blockId}>
      <ComponentBlockActionScope
        block={block}
        blockId={blockId}
        live={live.actions}
        {...(title ? { title } : {})}
      >
        {actions => children(actions, { block: live.block ?? block, live: live.live })}
      </ComponentBlockActionScope>
    </div>
  );
}

/**
 * The session action scope of an agent `openui` fence: the fence card's `choice` options and
 * each persisted extension render's actions run through the session. A live extension render
 * also opens its live session while it is visible.
 */
export function SessionOpenUIActionScope({
  blockId,
  block,
  componentId,
  live,
  children,
}: OpenUIActionScopeProps) {
  const title = useSessionComponentTitle(componentId);
  if (live && blockId !== null) {
    return (
      <LiveOpenUIActionScope block={block} blockId={blockId} title={title}>
        {children}
      </LiveOpenUIActionScope>
    );
  }
  return (
    <ComponentBlockActionScope block={block} blockId={blockId} {...(title ? { title } : {})}>
      {actions => children(actions, { block, live: LIVE_NONE })}
    </ComponentBlockActionScope>
  );
}
