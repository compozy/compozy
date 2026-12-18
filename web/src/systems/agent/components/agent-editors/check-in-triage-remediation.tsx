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

function formatProviderName(provider: string): string {
  const normalized = provider.trim().toLowerCase();
  if (!normalized) return "This provider";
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
  const current = formatProviderName(remediation.current_provider);
  const suggestedNames: string[] = [];
  for (const provider of remediation.suggested_providers) {
    const formatted = formatProviderName(provider);
    if (formatted) suggestedNames.push(formatted);
  }
  const suggested = suggestedNames.join(", ");
  const isConfigUnavailable = remediation.code === "triage_config_unavailable";

  return (
    <Alert data-testid="triage-remediation-banner" variant="warning">
      <ShieldAlert aria-hidden="true" className="size-4" />
      <AlertTitle>
        {isConfigUnavailable
          ? `${current} check-in model settings were rejected`
          : `${current} cannot run read-only background check-ins`}
      </AlertTitle>
      <AlertDescription className="flex flex-col gap-1">
        <p>
          {isConfigUnavailable
            ? "Choose a valid check-in model or runtime option in agent settings."
            : "Pick a check-in model that supports read-only mode; your main conversation model stays unchanged."}
        </p>
        {suggested ? (
          <p className="text-fg-2">
            Supported providers: <span className="font-medium text-fg">{suggested}</span>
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
          Open runtime settings
        </Button>
      </AlertActions>
    </Alert>
  );
}
