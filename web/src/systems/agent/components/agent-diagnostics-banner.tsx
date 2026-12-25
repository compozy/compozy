import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { AlertTriangle, ChevronRight } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@compozy/ui";

import type { AgentPayload } from "../types";

export interface AgentDiagnosticsBannerProps {
  diagnostics: NonNullable<AgentPayload["diagnostics"]>;
}

/** The plain message leads; the file location and error kind stay one click deeper. */
export function AgentDiagnosticsBanner({ diagnostics }: AgentDiagnosticsBannerProps) {
  const locale = useLocale();

  if (diagnostics.length === 0) return null;
  return (
    <Alert variant="warning" data-testid="agent-diagnostics-banner" role="status">
      <AlertTriangle className="size-4" aria-hidden="true" />
      <AlertTitle>{m.agent_this_agents_file_has_errors({}, { locale })}</AlertTitle>
      <AlertDescription>
        <ul className="mt-2 flex flex-col gap-1">
          {diagnostics.map(item => (
            <li key={`${item.path}:${item.error_kind}:${item.message}`}>{item.message}</li>
          ))}
        </ul>
        <Collapsible className="mt-2">
          <CollapsibleTrigger
            className="group/agent-diagnostics"
            render={
              <Button
                className="-ml-2 gap-1"
                data-testid="agent-diagnostics-details"
                size="sm"
                type="button"
                variant="ghost"
              />
            }
          >
            <ChevronRight
              aria-hidden="true"
              className="size-3.5 transition-transform group-data-panel-open/agent-diagnostics:rotate-90"
            />
            {m.agent_details({}, { locale })}
          </CollapsibleTrigger>
          <CollapsibleContent>
            <ul className="mt-1 flex flex-col gap-1.5">
              {diagnostics.map(item => (
                <li
                  className="font-mono text-mono-id text-muted-foreground"
                  data-testid="agent-diagnostic-item"
                  key={`${item.path}:${item.error_kind}:${item.message}`}
                >
                  {item.path ? `${item.path} · ` : null}
                  {item.error_kind}
                </li>
              ))}
            </ul>
          </CollapsibleContent>
        </Collapsible>
      </AlertDescription>
    </Alert>
  );
}
