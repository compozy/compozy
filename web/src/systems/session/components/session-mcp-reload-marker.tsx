import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, Plug } from "@compozy/ui/icons";

import { Marker } from "@compozy/ui";

import { mcpReloadDetail, type SessionMCPReloadView } from "../lib/session-mcp-reload-event";

export interface SessionMCPReloadMarkerProps {
  reload: SessionMCPReloadView;
}

/**
 * One quiet transcript line per MCP reload at a message boundary (`_uiux.md` S4). A failed reload
 * says the message wasn't sent: it stays in the composer, and sending it again retries.
 */
export function SessionMCPReloadMarker({ reload }: SessionMCPReloadMarkerProps) {
  const locale = useLocale();

  if (reload.outcome === "failed") {
    return (
      <Marker icon={<AlertCircle />} role="alert" tone="warning" data-testid="session-mcp-reload">
        <b>
          {m.transcript_couldnt_start({}, { locale })}{" "}
          {reload.runtime ?? m.transcript_the_coding_agent({}, { locale })}{" "}
          {m.transcript_with_the_new_mcp_servers({}, { locale })}
        </b>{" "}
        {m.transcript_your_message_wasnt_sent({}, { locale })}
      </Marker>
    );
  }
  return (
    <Marker icon={<Plug />} role="status" tone="neutral" data-testid="session-mcp-reload">
      <b>{m.transcript_mcp_servers_updated({}, { locale })}</b> · {mcpReloadDetail(reload, locale)}
    </Marker>
  );
}
