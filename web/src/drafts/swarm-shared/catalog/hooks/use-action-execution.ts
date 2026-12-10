/**
 * Shared run state for catalog `action` controls.
 * Locks the control while a run is in flight or a policy blocks it, and runs the action once.
 */
import { useState } from "react";

import { toast } from "@compozy/ui";

import type { CatalogAction } from "../catalog-types";

const LOCAL_IN_FLIGHT_MS = 320;

export function useActionExecution(action: CatalogAction, onRun?: (action: CatalogAction) => void) {
  const [localInFlight, setLocalInFlight] = useState(false);

  const inFlight = Boolean(action.inFlight) || localInFlight;
  const blocked = Boolean(action.disabledReason);
  const disabled = blocked || inFlight;

  const execute = () => {
    if (disabled) return;
    setLocalInFlight(true);
    onRun?.(action);
    toast.message(`Ran ${action.label} (${action.tool})`);
    window.setTimeout(() => setLocalInFlight(false), LOCAL_IN_FLIGHT_MS);
  };

  return { blocked, disabled, execute, inFlight };
}
