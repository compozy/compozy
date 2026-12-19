import { useState } from "react";
import {
  Button,
  ListGroup,
  ListingRow,
  Popover,
  PopoverContent,
  PopoverTrigger,
  toast,
} from "@compozy/ui";
import { Globe, ServerIcon } from "@compozy/ui/icons";
import { useBrowserDevServers, useBrowserTabs, type BrowserScope } from "@/systems/browser";
import { normalizeComputerId } from "@/lib/computer-scope";
import { useDesktop, useOsShell } from "@/systems/os";
import { useProfileReadScopeParams } from "@/systems/profiles";
import { useOpenSessionBrowser } from "../hooks/use-open-session-browser";

export interface SessionBrowserProps {
  scope: BrowserScope;
  sessionId: string;
  readOnly: boolean;
}

export function SessionBrowserActions({
  scope,
  sessionId,
  windowId,
  readOnly,
}: SessionBrowserProps & { windowId: string }) {
  const { coordinator } = useOsShell();
  const peer = useDesktop(state => {
    const source = state.windows[windowId];
    if (!source?.inSplit) return null;
    return (
      Object.values(state.windows).find(win => {
        if (win.tabId !== source.tabId || !win.route.pathname.startsWith("/browser")) return false;
        const { search } = win.route;
        const computer = typeof search.computer === "string" ? search.computer : undefined;
        return (
          search.workspace === scope.workspaceId &&
          normalizeComputerId(computer) === normalizeComputerId(scope.computerId)
        );
      })?.id ?? null
    );
  });
  const label = peer ? "Close Browser split" : "Open Browser split";
  const canOperate = !useProfileReadScopeParams().all_profiles && !readOnly;
  const openBrowser = useOpenSessionBrowser(scope);
  const [showPicker, setShowPicker] = useState(false);
  const servers = useBrowserDevServers(scope, Boolean(openBrowser) && canOperate);
  const { open } = useBrowserTabs(scope, false);
  if (!openBrowser) return null;
  const available = servers.data?.servers?.filter(server => server.session_id === sessionId) ?? [];
  const single = available.length === 1 ? available[0] : undefined;
  const openServer = (url: string) => {
    setShowPicker(false);
    open.mutate(
      {
        url,
        browser_profile: "default",
        ephemeral: false,
        reuse_existing: true,
        reveal: false,
        runtime: "auto",
        viewport: { mode: "fill", width: 0, height: 0 },
      },
      {
        onSuccess: result => openBrowser("tab_id" in result ? result.tab_id : undefined),
        onError: error => toast.error(error.message),
      }
    );
  };
  return (
    <>
      <Button
        size="icon-sm"
        type="button"
        variant="quiet"
        aria-label={label}
        title={label}
        aria-pressed={Boolean(peer)}
        onClick={() => {
          if (peer) void coordinator.userClose(peer);
          else openBrowser();
        }}
      >
        <Globe />
      </Button>
      {canOperate && single ? (
        <Button
          type="button"
          size="sm"
          variant="secondary"
          aria-label={`Open ${single.url} in Browser`}
          disabled={open.isPending}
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
                disabled={open.isPending}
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
