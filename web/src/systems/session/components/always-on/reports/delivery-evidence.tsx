import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { Disclosure, Pill } from "@compozy/ui";
import { useNavigate } from "@tanstack/react-router";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";

import type { DeliveryGap } from "../../../lib/delivery-gap";
import { SessionTurnLink } from "../session-turn-link";

const STEP = {
  done: { tone: "neutral", label: m.session_background_delivery_step_done },
  failed: { tone: "warning", label: m.session_background_delivery_step_failed },
  unfinished: { tone: "warning", label: m.session_background_delivery_step_running },
} as const;

/**
 * The recorded steps behind the gap. A step has no address of its own, so the link opens the reply
 * that the check read, where each tool result is.
 */
export function DeliveryEvidence({ delivery }: { delivery: DeliveryGap }) {
  const locale = useLocale();
  const navigate = useNavigate();
  const computerId = useCurrentComputerId();
  const { steps, sessionId, turnId } = delivery;
  const linked = sessionId && turnId;
  if (steps.length === 0 && !linked) return null;
  return (
    <Disclosure label={m.session_background_delivery_evidence({}, { locale })}>
      <div className="flex flex-col gap-2 pt-2 text-small-body">
        {steps.length > 0 ? (
          <ol className="flex flex-col gap-1.5">
            {steps.map(step => (
              <li className="flex flex-wrap items-center justify-between gap-2" key={step.id}>
                <span className="min-w-0 font-mono text-mono-id text-fg wrap-anywhere">
                  {step.tool}
                </span>
                <Pill size="xs" tone={STEP[step.state].tone}>
                  {STEP[step.state].label({}, { locale })}
                </Pill>
              </li>
            ))}
          </ol>
        ) : null}
        {linked ? (
          <SessionTurnLink
            computer={isRemoteComputerId(computerId) ? computerId : undefined}
            onOpen={(id, search) => void navigate({ to: "/session/$id", params: { id }, search })}
            sessionId={sessionId}
            turnId={turnId}
          >
            {m.session_background_delivery_open_turn({}, { locale })}
          </SessionTurnLink>
        ) : null}
      </div>
    </Disclosure>
  );
}
