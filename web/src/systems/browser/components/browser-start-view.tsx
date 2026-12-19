import {
  Button,
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  formatRelativeTime,
  useTopbarSlot,
} from "@compozy/ui";
import { Globe, History, Settings } from "@compozy/ui/icons";
import { useProfileSwitcher } from "@/systems/profiles";
import { useStartController } from "../hooks/use-browser-start-controller";
import { browserLocation, browserPageTitle } from "../lib/browser-address";
import { BrowserApiError } from "../adapters/browser-http";
import type { BrowserWindowAppProps, BrowserTab } from "../types";
import { BrowserStartPage } from "./browser-start-page";
import type { StartTab } from "./browser-start-tabs";

function startTab(
  tab: BrowserTab,
  props: BrowserWindowAppProps,
  profile?: string,
  deadline?: string
): StartTab {
  const owner = tab.control.owner;
  const session = props.sessions?.find(s => "agent:" + s.id === owner)?.title;
  const agent = owner.startsWith("agent:");
  const driving = owner === "human:operator";
  const login = Boolean(deadline || tab.control.login_req_id);
  return {
    id: tab.tab_id,
    url: tab.url,
    title: browserPageTitle(tab.title, tab.url),
    session,
    profile,
    deadline,
    private: tab.browser_profile === "incognito",
    canClose: !props.readOnly,
    group: login ? "Needs you" : agent ? "Agents driving" : driving ? "Yours" : "Idle",
    status: login
      ? "Needs sign-in"
      : agent
        ? "Agent is driving" + (session ? " · " + session : "")
        : driving
          ? "You are driving"
          : owner === "unclaimed"
            ? "Idle"
            : "Another person is driving",
    tone: login ? "attn" : agent ? "info" : driving ? "success" : "faint",
  };
}

export function BrowserStartView(props: BrowserWindowAppProps & { focused?: boolean }) {
  useTopbarSlot({
    glyph: <Globe />,
    crumb: "Browser",
    actions: (
      <>
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label="Journal"
                onClick={() => props.onOpenJournal()}
              >
                <History />
              </Button>
            }
          />
          <TooltipContent>Journal</TooltipContent>
        </Tooltip>
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label="Browser settings"
                onClick={props.onOpenSettings}
              >
                <Settings />
              </Button>
            }
          />
          <TooltipContent>Settings</TooltipContent>
        </Tooltip>
      </>
    ),
  });
  const {
    tabs,
    logins,
    choices,
    profile,
    chooseProfile,
    open,
    close,
    closing,
    status,
    installing,
    engine,
    queued,
    send,
    servers,
    recent,
  } = useStartController(props);
  const seen = new Set(tabs.tabs.map(tab => browserLocation(tab.url).href));
  function unused({ url }: { url: string }) {
    const { href } = browserLocation(url);
    if (!href || seen.has(href)) return false;
    seen.add(href);
    return true;
  }
  const links = (servers.data?.servers ?? []).flatMap(server => {
    if (!unused(server)) return [];
    const { host, port } = browserLocation(server.url);
    return {
      url: server.url,
      title:
        (port ? ":" + port : host) +
        (server.label && server.label !== server.url ? " · " + server.label : ""),
      detail: props.sessions?.find(s => s.id === server.session_id)?.title ?? "",
    };
  });
  const visits = recent.entries
    .filter(unused)
    .slice(0, 6)
    .map(row => ({
      url: row.url,
      title: browserPageTitle("", row.url),
      detail: formatRelativeTime(row.created_at),
    }));
  const error = tabs.open.error ?? engine.install.error ?? engine.error;
  const code = error instanceof BrowserApiError ? error.code : undefined;
  return (
    <BrowserStartPage
      tabs={tabs.tabs.map(tab =>
        startTab(
          tab,
          props,
          tab.browser_profile === "default"
            ? undefined
            : choices.find(p => p.id === tab.browser_profile)?.name,
          logins.requests.find(r => r.tab_id === tab.tab_id && r.status === "pending")?.deadline_at
        )
      )}
      recent={visits}
      servers={links}
      profiles={choices}
      profile={profile}
      onProfile={chooseProfile}
      readOnly={props.readOnly}
      initialUrl={props.initialUrl}
      searchUrl={props.searchUrl}
      focused={props.focused}
      loading={tabs.isPending || (tabs.hasNextPage && !tabs.isError)}
      listError={tabs.isError}
      opening={tabs.open.isPending}
      closing={closing}
      noProject={!props.workspaceId}
      profileAction={props.readOnly && <ProfileChoice />}
      queued={queued}
      installing={installing ? status : undefined}
      limit={code === "browser_tab_limit_reached"}
      setup={
        code === "browser_host_setup_required" && error instanceof BrowserApiError
          ? error.remediation || "compozy browser setup"
          : undefined
      }
      error={
        error?.message ?? (status?.state === "failed" ? "Chromium could not install." : undefined)
      }
      onRetry={() => {
        if (tabs.open.error && tabs.open.variables) send(tabs.open.variables);
        else if (engine.error) void engine.refetch();
        else engine.install.mutate();
      }}
      onReload={() => void tabs.refetch()}
      onOpen={open}
      onClose={close}
      onJournal={props.onOpenJournal}
      onSettings={props.onOpenSettings}
      onOpenTab={props.onOpenTab}
    />
  );
}

function ProfileChoice() {
  const model = useProfileSwitcher();
  if (model.error)
    return (
      <Button variant="secondary" size="sm" onClick={model.retry}>
        Retry profiles
      </Button>
    );
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            variant="secondary"
            size="sm"
            className="justify-self-start"
            disabled={model.isLoading}
          >
            Choose profile
          </Button>
        }
      />
      <DropdownMenuContent>
        {model.rows.map(row => (
          <DropdownMenuItem
            key={row.name}
            disabled={Boolean(row.disabledReason)}
            onClick={() => model.selectProfile(row.name)}
          >
            {row.name}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
