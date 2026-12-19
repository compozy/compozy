import {
  Button,
  ListGroup,
  ListingRow,
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@compozy/ui";
import { Globe, ServerIcon } from "@compozy/ui/icons";
import {
  useSessionBrowserActions,
  type SessionBrowserProps,
} from "../hooks/use-session-browser-actions";

export type { SessionBrowserProps };

export function SessionBrowserActions(props: SessionBrowserProps & { windowId: string }) {
  const actions = useSessionBrowserActions(props);
  if (!actions) return null;
  const {
    label,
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
      <Button
        size="icon-sm"
        type="button"
        variant="quiet"
        aria-label={label}
        title={label}
        aria-pressed={split}
        onClick={toggleSplit}
      >
        <Globe />
      </Button>
      {canOperate && single ? (
        <Button
          type="button"
          size="sm"
          variant="secondary"
          aria-label={`Open ${single.url} in Browser`}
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
                aria-label="Dev servers"
                disabled={opening}
              />
            }
          >
            <ServerIcon />
            {available.length}
          </PopoverTrigger>
          <PopoverContent className="w-80 p-1" align="end">
            <ListGroup label="Dev servers">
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
                    aria-label={`Open ${server.url} in Browser`}
                    onClick={() => openServer(server.url)}
                  >
                    Open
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
