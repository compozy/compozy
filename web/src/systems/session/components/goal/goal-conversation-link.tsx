import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { ArrowUpRight } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";
import type { ComponentProps } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";

/** Opens the session where a linked Goal works, on the computer that the chat shows. */
export function GoalConversationLink({
  sessionId,
  ...props
}: { sessionId: string } & Pick<ComponentProps<typeof Button>, "className" | "size" | "variant">) {
  const locale = useLocale();
  const computerId = useCurrentComputerId();
  const search = isRemoteComputerId(computerId) ? { computer: computerId } : undefined;
  return (
    <Button
      data-testid="goal-open-conversation"
      nativeButton={false}
      render={<Link params={{ id: sessionId }} search={search} to="/session/$id" />}
      role="link"
      {...props}
    >
      {m.session_inspector_goal_open_conversation({}, { locale })}
      <ArrowUpRight aria-hidden="true" className="size-3" />
    </Button>
  );
}
