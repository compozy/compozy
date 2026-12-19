import { Button, Empty, ListGroup, ListingRow, Pill, Spinner } from "@compozy/ui";
import { AlertCircle, Globe, History, ServerIcon, ShieldAlert } from "@compozy/ui/icons";
import { recent, servers, tabs } from "@/systems/browser/mocks/browser-fixtures";
import { EngineProgress, HostSetup } from "@/systems/browser/components/engine-status";
import { visit, type Scene } from "./navigation";

const loadingMessages: Record<string, string> = {
  loading: "Loading checkout…",
  restoring: "Restoring checkout · 390 × 844 · 100%",
  retrying: "Restoring this page · Attempt 2 of 3",
};

const failures = {
  blocked: {
    icon: ShieldAlert,
    title: "CompozyOS blocked this address",
    description: "Enter an HTTP or HTTPS address.",
    cause: "browser_navigation_blocked",
    label: "Edit address",
  },
  crash: {
    icon: AlertCircle,
    title: "This page stopped after three attempts",
    description: "Reload the page to try again.",
    cause: "render-process-gone",
    label: "Reload",
  },
  unreachable: {
    icon: AlertCircle,
    title: "This site is unreachable",
    description: "Check that the dev server is running.",
    cause: "ERR_CONNECTION_REFUSED",
    label: "Retry",
  },
};

function StartStatus({ state, viewer }: Scene) {
  if (state === "installing") return <EngineProgress />;
  if (state === "setup") return <HostSetup />;
  const message = loadingMessages[state];
  if (message)
    return (
      <div className="flex items-center justify-center gap-2 text-muted-foreground">
        <Spinner />
        {message}
      </div>
    );
  const { label, ...details } =
    failures[state === "blocked" || state === "crash" ? state : "unreachable"];
  function retry() {
    if (state === "blocked") document.getElementById("browser-address")?.focus();
    else visit("tab", "desktop");
  }
  return (
    <Empty
      {...details}
      action={
        <Button disabled={viewer} onClick={retry}>
          {label}
        </Button>
      }
    />
  );
}

export function BrowserStart({ state, viewer }: Scene) {
  const empty = state === "empty";
  if (state !== "idle" && !empty) {
    return (
      <div className="flex flex-1 items-center justify-center px-6 py-10">
        <div className="w-full max-w-md" aria-live="polite">
          <StartStatus state={state} viewer={viewer} />
        </div>
      </div>
    );
  }
  return (
    <div className="@container flex-1 overflow-y-auto">
      <div className="mx-auto grid w-full max-w-6xl gap-8 p-6 @3xl:grid-cols-[1.2fr_1fr] @3xl:p-10">
        <section className="min-w-0">
          <ListGroup
            label="Live browser tabs"
            count={empty ? 0 : tabs.length}
            actions={
              <Button size="sm" variant="ghost" onClick={() => visit("journal")}>
                <History />
                Workspace Journal
              </Button>
            }
          >
            {empty ? (
              <Empty
                icon={Globe}
                title="No live browser tabs"
                description="Enter an address or open a dev server."
              />
            ) : (
              tabs.map(({ title, detail, state: tabState, url }) => (
                <ListingRow key={url}>
                  <ListingRow.Icon>
                    <Globe className="size-4" />
                  </ListingRow.Icon>
                  <ListingRow.Main>
                    <ListingRow.Title>{title}</ListingRow.Title>
                    <ListingRow.Description>{url}</ListingRow.Description>
                    <ListingRow.Meta>
                      <Pill tone={tabState === "login" ? "attn" : "neutral"} form="plain">
                        <Pill.Dot />
                        {tabState === "login" ? "Needs you" : "Live"}
                      </Pill>
                      {detail}
                    </ListingRow.Meta>
                  </ListingRow.Main>
                  <Button variant="secondary" size="sm" onClick={() => visit("tab", tabState)}>
                    View tab
                  </Button>
                </ListingRow>
              ))
            )}
          </ListGroup>
        </section>
        <section className="min-w-0 space-y-6">
          <ListGroup label="Dev servers" count={servers.length}>
            {servers.map(server => (
              <ListingRow key={server.port}>
                <ListingRow.Icon>
                  <ServerIcon className="size-4" />
                </ListingRow.Icon>
                <ListingRow.Main>
                  <ListingRow.Title>
                    :{server.port} · {server.process}
                  </ListingRow.Title>
                  <ListingRow.Description>
                    {server.session} · {server.branch}
                  </ListingRow.Description>
                </ListingRow.Main>
                <Button
                  variant="ghost"
                  size="sm"
                  disabled={viewer}
                  onClick={() =>
                    visit("tab", "desktop", { url: "http://localhost:" + server.port })
                  }
                >
                  Open
                </Button>
              </ListingRow>
            ))}
          </ListGroup>
          <ListGroup label="Recent URLs">
            {empty ? (
              <Empty icon={History} title="No recent URLs" />
            ) : (
              recent.map(page => (
                <ListingRow key={page.url}>
                  <ListingRow.Icon>
                    <History className="size-4" />
                  </ListingRow.Icon>
                  <ListingRow.Main>
                    <ListingRow.Title>{page.title}</ListingRow.Title>
                    <ListingRow.Description>{page.url}</ListingRow.Description>
                    <ListingRow.Meta>{page.age}</ListingRow.Meta>
                  </ListingRow.Main>
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={viewer}
                    onClick={() => visit("tab", "desktop", { url: page.url })}
                  >
                    Open
                  </Button>
                </ListingRow>
              ))
            )}
          </ListGroup>
        </section>
      </div>
    </div>
  );
}
