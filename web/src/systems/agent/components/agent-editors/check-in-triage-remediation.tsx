import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/** Canonical warning alert when the agent's provider cannot run read-only triage checks. */
import { Settings2, ShieldAlert } from "@compozy/ui/icons";

import { Alert, AlertActions, AlertDescription, AlertTitle, Button } from "@compozy/ui";

import type { TriageRemediation } from "../../types";

const PROVIDER_LABELS: Record<string, string> = {
  claude: "Claude",
  codex: "Codex",
  cursor: "Cursor",
  gemini: "Gemini",
  opencode: "OpenCode",
};

function formatProviderName(provider: string, locale: Locale = getLocale()): string {
  const normalized = provider.trim().toLowerCase();
  if (!normalized) return m.agent_editors_this_provider({}, { locale });
  return PROVIDER_LABELS[normalized] ?? provider.charAt(0).toUpperCase() + provider.slice(1);
}

export interface CheckInTriageRemediationProps {
  remediation: TriageRemediation;
  readOnly: boolean;
  onOpenRuntimeSettings: () => void;
}

export function CheckInTriageRemediation({
  remediation,
  readOnly,
  onOpenRuntimeSettings,
}: CheckInTriageRemediationProps) {
  const locale = useLocale();

  const current = formatProviderName(remediation.current_provider, locale);
  const suggestedNames: string[] = [];
  for (const provider of remediation.suggested_providers) {
    const formatted = formatProviderName(provider, locale);
    if (formatted) suggestedNames.push(formatted);
  }
  const suggested = suggestedNames.join(", ");
  const isConfigUnavailable = remediation.code === "triage_config_unavailable";

  return (
    <Alert data-testid="triage-remediation-banner" variant="warning">
      <ShieldAlert aria-hidden="true" className="size-4" />
      <AlertTitle>
        {isConfigUnavailable
          ? m.agent_editors_current_check_in_model_settings_were_rejected({ current }, { locale })
          : m.agent_editors_current_cannot_run_read_only_background_check_ins(
              { current },
              { locale }
            )}
      </AlertTitle>
      <AlertDescription className="flex flex-col gap-1">
        <p>
          {isConfigUnavailable
            ? m.agent_editors_choose_a_valid_check_in_model_or_runtime({}, { locale })
            : m.agent_editors_pick_a_check_in_model_that_supports_read({}, { locale })}
        </p>
        {suggested ? (
          <p className="text-fg-2">
            {m.agent_editors_supported_providers({}, { locale })}
            <span className="font-medium text-fg">{suggested}</span>
          </p>
        ) : null}
      </AlertDescription>
      <AlertActions>
        <Button
          disabled={readOnly}
          onClick={onOpenRuntimeSettings}
          size="xs"
          type="button"
          variant="secondary"
        >
          <Settings2 aria-hidden="true" className="size-3.5" />
          {m.agent_editors_open_runtime_settings({}, { locale })}
        </Button>
      </AlertActions>
    </Alert>
  );
}
