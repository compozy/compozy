import { MessagePrimitive } from "@assistant-ui/react";
import * as composer from "@compozy/i18n/messages/composer";
import * as m from "@compozy/i18n/messages/session_api";
import { useLocale } from "@compozy/i18n/react";
import { Button, Dock } from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { HeldActionScope } from "../adapters/held-actions-api";
import type { ComponentToolApprovalStatus } from "../adapters/session-component-api";
import { heldReceiptOptions } from "../lib/session-component-query-options";
import {
  useHeldActionDecision,
  useHeldActionQueue,
  useHeldActionTurn,
} from "../hooks/use-held-actions";
import { useSessionRuntimeRenderContext } from "../hooks/use-session-runtime-render-context";
import { HeldActionDock, HeldActionReceipt } from "./held-action-dock";
import type { SessionDecisionDockProps } from "./session-decision-dock";

function useHeldScope(): HeldActionScope {
  const runtime = useSessionRuntimeRenderContext();
  return {
    computerId: useCurrentComputerId(),
    sessionId: runtime?.sessionId ?? "",
    workspaceId: runtime?.workspaceId ?? "",
    profile: runtime?.sessionProfileName ?? "",
  };
}

export function SessionHeldActions({
  sessionId,
  workspaceId,
  enabled,
  children,
}: SessionDecisionDockProps & { children: ReactNode }) {
  const scope = useHeldScope();
  if (
    !enabled ||
    !scope.profile ||
    scope.sessionId !== sessionId ||
    scope.workspaceId !== workspaceId
  )
    return children;
  return (
    <HeldQueue key={JSON.stringify(scope)} scope={scope}>
      {children}
    </HeldQueue>
  );
}

function HeldQueue({ scope, children }: { scope: HeldActionScope; children: ReactNode }) {
  const { id, pending, count, dismiss, announce, query } = useHeldActionQueue(scope);
  if (id)
    return (
      <HeldDecision
        key={id}
        scope={scope}
        id={id}
        pending={pending}
        count={count}
        dismiss={dismiss}
        announce={announce}
      />
    );
  return (
    <>
      {query.isError ? <HeldReadError retry={() => void query.refetch()} /> : null}
      {children}
    </>
  );
}

function HeldDecision({
  scope,
  id,
  pending,
  count,
  dismiss,
  announce,
}: {
  scope: HeldActionScope;
  id: string;
  pending: ComponentToolApprovalStatus | undefined;
  count: number;
  dismiss: () => void;
  announce: boolean;
}) {
  const { approval, receipt, ...decision } = useHeldActionDecision(scope, id, pending, dismiss);
  const open = useHeldActionTurn(scope, id);
  if (!approval)
    return receipt.isError ? (
      <HeldReadError retry={() => void receipt.refetch()} dismiss={dismiss} />
    ) : null;
  return (
    <HeldActionDock
      {...decision}
      approval={approval}
      announce={announce}
      countLabel={count > 1 ? `1/${count}` : null}
      onDismiss={dismiss}
      onOpenTurn={open}
    />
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

function HeldReadError({ retry, dismiss }: { retry: () => void; dismiss?: () => void }) {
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
