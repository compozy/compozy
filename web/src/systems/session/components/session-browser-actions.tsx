import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  ListGroup,
  ListingRow,
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@compozy/ui";
import { ServerIcon } from "@compozy/ui/icons";
import {
  useSessionBrowserActions,
  type SessionBrowserProps,
} from "../hooks/use-session-browser-actions";
import { useSessionBrowserSummary } from "../hooks/use-session-browser-summary";
import { SessionBrowserButton } from "./session-browser-button";

export type { SessionBrowserProps };

export function SessionBrowserActions(
  props: SessionBrowserProps & { windowId: string; agentName: string }
) {
  const locale = useLocale();

  const actions = useSessionBrowserActions(props);
  const summary = useSessionBrowserSummary({ ...props, shownTabId: actions?.shownTabId });
  if (!actions) return null;
  const {
    split,
    toggleSplit,
    canOperate,
    available,
    single,
    opening,
    openServer,
    showPicker,
    setShowPicker,
  } = actions;
  return (
    <>
      <SessionBrowserButton summary={summary} open={split} onToggle={toggleSplit} />
      {canOperate && single ? (
        <Button
          type="button"
          size="sm"
          variant="secondary"
          aria-label={m.session_work_open_url_in_browser({ url: single.url }, { locale })}
          disabled={opening}
          onClick={() => openServer(single.url)}
        >
          <ServerIcon />
          {single.url.replace(/^https?:\/\/localhost/, "")}
        </Button>
      ) : null}
      {canOperate && available.length > 1 ? (
        <Popover open={showPicker} onOpenChange={setShowPicker}>
          <PopoverTrigger
            render={
              <Button
                type="button"
                size="sm"
                variant="secondary"
                aria-label={m.session_work_dev_servers({}, { locale })}
                disabled={opening}
              />
            }
          >
            <ServerIcon />
            {available.length}
          </PopoverTrigger>
          <PopoverContent className="w-80 p-1" align="end">
            <ListGroup label={m.session_work_dev_servers({}, { locale })}>
              {available.map(server => (
                <ListingRow key={server.url}>
                  <ListingRow.Main>
                    <ListingRow.Title>{server.url}</ListingRow.Title>
                    <ListingRow.Description>{server.label}</ListingRow.Description>
                  </ListingRow.Main>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    aria-label={m.session_work_open_url_in_browser({ url: server.url }, { locale })}
                    onClick={() => openServer(server.url)}
                  >
                    {m.session_work_open({}, { locale })}
                  </Button>
                </ListingRow>
              ))}
            </ListGroup>
          </PopoverContent>
        </Popover>
      ) : null}
    </>
  );
}
