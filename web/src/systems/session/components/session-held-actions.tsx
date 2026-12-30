import { MessagePrimitive } from "@assistant-ui/react";
import * as composer from "@compozy/i18n/messages/composer";
import * as m from "@compozy/i18n/messages/session_api";
import { useLocale } from "@compozy/i18n/react";
import { Button, Dock } from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";
import * as cards from "@compozy/i18n/messages/transcript_cards";
import { useHeldQueueFocus } from "../hooks/use-held-action-focus";
import { Activity, useState, type ReactNode } from "react";

import type { HeldActionScope } from "../adapters/held-actions-api";
import type { ComponentToolApprovalStatus } from "../adapters/session-component-api";
import { heldReceiptOptions } from "../lib/session-component-query-options";
import {
  useHeldActionDecision,
  useHeldActionQueue,
  useHeldActionTurn,
} from "../hooks/use-held-actions";
import { useRelayedAsks } from "../hooks/use-relayed-asks";
import { useDockUncertain } from "../hooks/use-companion-uncertain";
import { UncertainActionDock } from "./uncertain-action-row";
import { useHeldScope } from "../hooks/use-held-scope";
import { HeldActionDock, HeldActionReceipt } from "./held-action-dock";
import type { SessionDecisionDockProps } from "./session-decision-dock";

interface HeldQueueProps {
  children: ReactNode;
  onEditingChange?: (editing: boolean) => void;
}

export function SessionHeldActions({
  sessionId,
  workspaceId,
  enabled,
  children,
  onEditingChange,
}: SessionDecisionDockProps & HeldQueueProps) {
  const scope = useHeldScope();
  if (
    !enabled ||
    !scope.profile ||
    scope.sessionId !== sessionId ||
    scope.workspaceId !== workspaceId
  )
    return children;
  return (
    <HeldQueue key={JSON.stringify(scope)} scope={scope} onEditingChange={onEditingChange}>
      {children}
    </HeldQueue>
  );
}

function HeldQueue({
  scope,
  children,
  onEditingChange,
}: HeldQueueProps & { scope: HeldActionScope }) {
  const { id, pending, snapshot, count, hasNext, dismiss, announce, query } =
    useHeldActionQueue(scope);
  const focus = useHeldQueueFocus(scope.sessionId, id, onEditingChange);
  if (id)
    return (
      <div {...focus} tabIndex={-1} className="min-w-0">
        <HeldDecision
          key={id}
          snapshot={snapshot}
          relay={children}
          scope={scope}
          id={id}
          pending={pending}
          count={count}
          hasNext={hasNext}
          dismiss={dismiss}
          announce={announce}
        />
      </div>
    );
  return (
    <OperationSlot scope={scope}>
      {query.isError ? <HeldReadError retry={() => void query.refetch()} /> : null}
      {children}
    </OperationSlot>
  );
}

function HeldDecision({
  scope,
  id,
  pending,
  snapshot,
  relay,
  count,
  hasNext,
  dismiss,
  announce,
}: {
  scope: HeldActionScope;
  id: string;
  pending: ComponentToolApprovalStatus | undefined;
  snapshot: ComponentToolApprovalStatus | undefined;
  relay: ReactNode;
  count: number;
  hasNext: boolean;
  dismiss: () => void;
  announce: boolean;
}) {
  const { asks } = useRelayedAsks(scope.sessionId, scope.workspaceId);
  const { approval, receipt, ...decision } = useHeldActionDecision(
    scope,
    id,
    pending,
    dismiss,
    hasNext || asks.length > 0,
    snapshot
  );
  const open = useHeldActionTurn(scope, id);
  if (!approval)
    return receipt.isError ? (
      <HeldReadError retry={() => void receipt.refetch()} dismiss={dismiss} />
    ) : null;
  const total = count + asks.length;
  const dock = (
    <HeldActionDock
      {...decision}
      approval={approval}
      announce={announce}
      countLabel={total > 1 ? `1/${total}` : null}
      onDismiss={dismiss}
      onOpenTurn={open}
    />
  );
  const content =
    approval.execution_status === "uncertain" ? (
      <OperationSlot scope={scope} instanceId={approval.instance_id} approvalId={id}>
        {dock}
      </OperationSlot>
    ) : (
      dock
    );
  return (
    <HeldOrRelay relay={relay} count={asks.length}>
      {content}
      {decision.checking && receipt.isError ? (
        <HeldReadError retry={() => void receipt.refetch()} dismiss={dismiss} />
      ) : null}
    </HeldOrRelay>
  );
}

function HeldOrRelay({
  children,
  relay,
  count,
}: {
  children: ReactNode;
  relay: ReactNode;
  count: number;
}) {
  const [showRelay, setShowRelay] = useState(false);
  const locale = useLocale();
  const showing = count > 0 && showRelay;
  return (
    <>
      {count > 0 ? (
        <Button type="button" size="xs" variant="link" onClick={() => setShowRelay(!showing)}>
          {showing
            ? cards.transcript_cards_held_return({}, { locale })
            : cards.transcript_cards_held_child({ count }, { locale })}
        </Button>
      ) : null}
      <Activity mode={showing ? "hidden" : "visible"}>{children}</Activity>
      {showing ? relay : null}
    </>
  );
}

function OperationSlot({
  scope,
  instanceId,
  approvalId,
  children,
}: {
  scope: HeldActionScope;
  instanceId?: string;
  approvalId?: string;
  children: ReactNode;
}) {
  const model = useDockUncertain(scope, instanceId);
  const item = model.items.find(row =>
    approvalId ? row.approval_id === approvalId : row.session_id === scope.sessionId
  );
  if (item) return <UncertainActionDock key={item.id} item={item} model={model} />;
  return (
    <>
      {model.error ? <OperationReadError message={model.error} retry={model.onRetry} /> : null}
      {children}
    </>
  );
}

function OperationReadError({ message, retry }: { message: string; retry: () => void }) {
  const locale = useLocale();
  return (
    <Dock.Status tone="destructive" role="status">
      {message}
      <Button type="button" variant="link" size="xs" onClick={retry}>
        {composer.composer_retry({}, { locale })}
      </Button>
    </Dock.Status>
  );
}

/** Render the daemon's receipt instead of the synthetic prompt and its instructions. */
export function HeldActionTurnReceipt({ approvalId }: { approvalId: string }) {
  const scope = useHeldScope();
  const receipt = useQuery({
    ...heldReceiptOptions(scope, approvalId),
    enabled: Boolean(scope.profile && scope.sessionId),
  });
  return (
    <MessagePrimitive.Root className="w-full min-w-0 py-2" data-synthetic="approval_result">
      {receipt.data && receipt.data.approval_status !== "pending" ? (
        <HeldActionReceipt approval={receipt.data} />
      ) : receipt.isError ? (
        <HeldReadError retry={() => void receipt.refetch()} />
      ) : null}
    </MessagePrimitive.Root>
  );
}

export function HeldReadError({ retry, dismiss }: { retry: () => void; dismiss?: () => void }) {
  const locale = useLocale();
  return (
    <Dock>
      <Dock.Status role="status" tone="destructive">
        {m.session_api_failed_to_load_approval({}, { locale })}
        <Button type="button" variant="link" size="xs" onClick={retry}>
          {composer.composer_retry({}, { locale })}
        </Button>
        {dismiss ? (
          <Button type="button" variant="quiet" size="xs" onClick={dismiss}>
            {composer.composer_dismiss({}, { locale })}
          </Button>
        ) : null}
      </Dock.Status>
    </Dock>
  );
}
