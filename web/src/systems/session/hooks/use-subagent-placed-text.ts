import { useLocale } from "@compozy/i18n/react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { findComputerById, placementReasonText, useComputers } from "@/systems/computers";

import type { SubagentView } from "../components/subagents/types";

/**
 * Why the subagent runs there. The computer of the parent made the choice, so "this computer" is
 * right only while the parent is here.
 */
export function useSubagentPlacedText({ computer, placement }: SubagentView): string | null {
  const locale = useLocale();
  const parentComputerId = useCurrentComputerId();
  const { computers } = useComputers({
    enabled: isRemoteComputerId(parentComputerId),
    passive: true,
  });
  if (!placement) return null;
  // The text of the daemon is not in the language of the app, so an unknown reason shows no row.
  const text = placementReasonText(
    {
      reason: placement.reason,
      cause: placement.cause,
      message: "",
      agents: null,
      computerName: computer?.name,
      sourceName: findComputerById(computers, parentComputerId)?.name,
    },
    locale
  );
  return text || null;
}
