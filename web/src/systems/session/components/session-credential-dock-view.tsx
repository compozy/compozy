import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn, StateGlyph } from "@compozy/ui";
import { ChevronDown, ChevronUp } from "@compozy/ui/icons";
import { useId } from "react";

import {
  credentialClosedText,
  credentialFieldText,
  credentialItemsText,
  visibleText,
  type ApprovalDevice,
  type ApprovalScope,
} from "@/systems/credentials";

import { useCredentialDockFocus } from "../hooks/use-credential-dock-focus";
import { usePressGuard } from "../hooks/use-press-guard";
import type { SessionCredentialItem } from "../lib/session-credential-requests";
import { ComposerEdgeBanner } from "./composer-edge-banner";
import { SessionCredentialRequest } from "./session-credential-request";
import { SessionCredentialResultLine } from "./session-credential-result-line";

export interface SessionCredentialDockViewProps {
  items: readonly SessionCredentialItem[];
  /** The session on the screen. A request of another one comes from a subagent. */
  sessionId: string;
  device: Pick<ApprovalDevice, "context" | "key" | "offer">;
  /** The computer did not answer the last read. */
  offline: boolean;
  /** False in a view that can only read: the same requests, without buttons. */
  canAnswer: boolean;
  onApprove: (item: SessionCredentialItem, scope: ApprovalScope) => void;
  onDeny: (item: SessionCredentialItem) => void;
  onLeave: (requestId: string) => void;
  onSetUp: () => void;
}

/** What a request asks for: its item, or the number of its items. */
function itemText({ subject, request }: SessionCredentialItem, locale: Locale): string {
  return subject ? credentialItemsText(subject.value, locale) : visibleText(request.agent);
}

/**
 * The credential requests on the composer's top edge. It stays until each request is closed: it
 * folds, and it has no way to dismiss a request.
 */
export function SessionCredentialDockView(props: SessionCredentialDockViewProps) {
  const { items } = props;
  const locale = useLocale();
  return (
    <>
      {/* Always mounted, so a screen reader hears the first request too. */}
      <div aria-atomic="false" aria-live="polite" aria-relevant="additions" className="sr-only">
        {items.map(item => (
          <p
            key={`${item.request.request_id}:${item.state.kind === "settled" ? "settled" : "open"}`}
          >
            {item.state.kind === "settled"
              ? credentialClosedText(item.request, locale)
              : m.credentials_waiting_announcement({ what: itemText(item, locale) }, { locale })}
          </p>
        ))}
      </div>
      {items.length > 0 ? <CredentialBanner {...props} /> : null}
    </>
  );
}

function CredentialBanner(props: SessionCredentialDockViewProps) {
  const { items, sessionId, device, onLeave } = props;
  const locale = useLocale();
  const contentId = useId();
  const dock = useCredentialDockFocus(items);
  const { current, folded, open, others, settled } = dock;
  // Each change that can move a button starts the press guard again.
  const mayPress = usePressGuard(
    [
      current?.request.request_id,
      ...items.map(item => item.request.request_id),
      folded,
      settled.length,
      device.key?.key_id,
      device.offer?.kind,
    ].join()
  );
  const press = (action: () => void) => {
    if (mayPress()) action();
  };
  return (
    <ComposerEdgeBanner
      aria-label={m.credentials_password_requests({}, { locale })}
      className="flex max-h-[min(60dvh,32rem)] min-h-0 flex-col"
      data-folded={folded || undefined}
      data-testid="session-credential-dock"
    >
      {open.length > 0 ? (
        <DockHeader contentId={contentId} folded={folded} onFold={dock.toggleFold} open={open} />
      ) : null}
      {current && !folded ? (
        <div className="flex min-h-0 flex-col border-t border-line" id={contentId}>
          <SessionCredentialRequest
            {...props}
            item={current}
            key={current.request.request_id}
            onApprove={(item, scope) => press(() => props.onApprove(item, scope))}
            onDeny={item => press(() => props.onDeny(item))}
            onSetUp={() => press(props.onSetUp)}
          />
          <OtherRequests
            items={others}
            onReview={id => press(() => dock.review(id))}
            sessionId={sessionId}
          />
        </div>
      ) : null}
      {settled.map(item => (
        <SessionCredentialResultLine
          className={cn(open.length > 0 && "border-t border-line")}
          item={item}
          key={item.request.request_id}
          onLeave={() => onLeave(item.request.request_id)}
          title={itemText(item, locale)}
        />
      ))}
    </ComposerEdgeBanner>
  );
}

function DockHeader({
  open,
  folded,
  contentId,
  onFold,
}: {
  open: readonly SessionCredentialItem[];
  folded: boolean;
  contentId: string;
  onFold: () => void;
}) {
  const locale = useLocale();
  const what =
    open.length === 1
      ? itemText(open[0]!, locale)
      : m.credentials_passwords_count({ count: open.length.toLocaleString(locale) }, { locale });
  return (
    <div className="flex min-h-10 shrink-0 items-center gap-2.5 py-1.75 pr-2 pl-3">
      <StateGlyph state="attention" />
      <span className="min-w-0 flex-1 truncate text-transcript-meta font-medium text-fg-strong">
        {m.credentials_waiting_for_approval({ what }, { locale })}
      </span>
      <Button
        aria-controls={folded ? undefined : contentId}
        aria-expanded={!folded}
        aria-label={
          folded
            ? m.credentials_show_requests({}, { locale })
            : m.credentials_hide_requests({}, { locale })
        }
        onClick={onFold}
        size="icon-sm"
        type="button"
        variant="ghost"
      >
        {folded ? <ChevronUp aria-hidden="true" /> : <ChevronDown aria-hidden="true" />}
      </Button>
    </div>
  );
}

/** One line for each other request. It has no decision, because its command is not on the screen. */
function OtherRequests({
  items,
  sessionId,
  onReview,
}: {
  items: readonly SessionCredentialItem[];
  sessionId: string;
  onReview: (requestId: string) => void;
}) {
  const locale = useLocale();
  if (items.length === 0) return null;
  return (
    <ul
      aria-label={m.credentials_other_requests({}, { locale })}
      className="max-h-32 shrink-0 divide-y divide-line overflow-y-auto border-t border-line"
    >
      {items.map(item => {
        const { request, subject } = item;
        const agent = visibleText(subject?.value.agent ?? request.agent);
        const what = itemText(item, locale);
        const asker =
          subject?.value.requested_by === "operator"
            ? m.credentials_asked_by_you_inline({}, { locale })
            : m.credentials_asked_by({ agent }, { locale });
        const parts = [
          ...(subject ? [what] : []),
          ...(subject
            ? [subject.value.fields.map(field => credentialFieldText(field, locale)).join(", ")]
            : []),
          request.session_id === sessionId ? null : asker,
        ].filter(part => part !== null);
        return (
          <li
            className="flex min-h-10 items-center gap-2.5 py-1 pr-2 pl-3"
            data-testid={`session-credential-line-${request.request_id}`}
            key={request.request_id}
          >
            <span className="min-w-0 flex-1 truncate text-transcript-caption text-fg-2">
              {parts.join(" · ") || agent}
            </span>
            <Button
              aria-label={m.credentials_review_item({ what }, { locale })}
              onClick={() => onReview(request.request_id)}
              size="sm"
              type="button"
              variant="ghost"
            >
              {m.credentials_review({}, { locale })}
            </Button>
          </li>
        );
      })}
    </ul>
  );
}
