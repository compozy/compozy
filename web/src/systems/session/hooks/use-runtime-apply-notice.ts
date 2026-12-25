import { useLocale } from "@compozy/i18n/react";
import { use, useState } from "react";

import {
  SessionPromptRuntimeActivityContext,
  SessionPromptRuntimeSessionContext,
} from "../contexts/session-prompt-runtime-context-value";
import {
  currentRuntimeApplyNotice,
  runtimeApplyTargetSettled,
  type RuntimeApplyTarget,
} from "../lib/runtime-apply-notice";

/** Tracks the last saved runtime selection and reports its effect from the live session. */
export function useRuntimeApplyNotice() {
  const locale = useLocale();

  const badge = use(SessionPromptRuntimeActivityContext);
  const runtime = use(SessionPromptRuntimeSessionContext)?.runtime;
  const [applyTarget, setApplyTarget] = useState<RuntimeApplyTarget | null>(null);
  const live = { badge, runtime };
  const applyNotice = applyTarget ? currentRuntimeApplyNotice(applyTarget, live, locale) : null;
  if (applyTarget && runtimeApplyTargetSettled(applyTarget, live)) setApplyTarget(null);
  return { applyNotice, setApplyTarget };
}
