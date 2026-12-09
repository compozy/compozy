import type { OpenUIActionScopeProps } from "@compozy/ui";

import { useSessionComponentTitle } from "../hooks/use-session-component-title";
import { ComponentBlockActionScope } from "./component-block-action-scope";

/**
 * The session action scope of an agent `openui` fence: the fence card's `choice` options and
 * each persisted extension render's actions run through the session.
 */
export function SessionOpenUIActionScope({
  blockId,
  block,
  componentId,
  children,
}: OpenUIActionScopeProps) {
  const title = useSessionComponentTitle(componentId);
  return (
    <ComponentBlockActionScope block={block} blockId={blockId} {...(title ? { title } : {})}>
      {children}
    </ComponentBlockActionScope>
  );
}
