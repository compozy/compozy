import { useLocale } from "@compozy/i18n/react";
import type { AgentAvatarAppearance } from "@compozy/ui";
import { Fragment } from "react";

import {
  BrowserNeedsYouCard,
  type BrowserNeedsYouCardProps,
} from "@/systems/browser/components/browser-needs-you-card";
import { browserSignInTitle } from "@/systems/browser/lib/browser-sign-in";

import type { SessionSignIn } from "../hooks/use-session-sign-in-requests";

export interface SessionSignInListProps {
  items: readonly SessionSignIn[];
  readOnly: boolean;
  /** The face of the agent of a session, when the conversation knows that agent. */
  appearanceOf?: (sessionId: string) => AgentAvatarAppearance | undefined;
  /** Draws the card of a request. Without it, the card offers no Chrome login. */
  renderCard?: (item: SessionSignIn, card: BrowserNeedsYouCardProps) => React.ReactNode;
  onOpenTab: (item: SessionSignIn) => void;
  onDecline: (item: SessionSignIn) => void;
  onDismiss: (item: SessionSignIn) => void;
}

function defaultCard(_: SessionSignIn, card: BrowserNeedsYouCardProps) {
  return <BrowserNeedsYouCard {...card} />;
}

/** The sign-in requests above the composer. A new request is announced once, politely. */
export function SessionSignInList({
  items,
  readOnly,
  appearanceOf,
  renderCard = defaultCard,
  onOpenTab,
  onDecline,
  onDismiss,
}: SessionSignInListProps) {
  const locale = useLocale();
  return (
    <>
      <div role="status" aria-atomic="false" aria-relevant="additions" className="sr-only">
        {items.map(({ request }) =>
          request.outcome === "pending" ? (
            <p key={request.id}>{browserSignInTitle(request, locale)}</p>
          ) : null
        )}
      </div>
      {items.length > 0 ? (
        <div className="space-y-2" data-slot="session-sign-in-list">
          {items.map(item => (
            <Fragment key={item.request.id}>
              {renderCard(item, {
                request: item.request,
                appearance: appearanceOf?.(item.request.sessionId),
                readOnly,
                onOpenTab: () => onOpenTab(item),
                onDecline: () => onDecline(item),
                onDismiss: () => onDismiss(item),
              })}
            </Fragment>
          ))}
        </div>
      ) : null}
    </>
  );
}
