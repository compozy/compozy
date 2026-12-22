/** Start: the address field, then this Browser's tabs in the groups of the strip. */
import { KeyRound, ServerIcon, History, X } from "@compozy/ui/icons";
import { useState } from "react";
import { Alert, AlertTitle, Button, ListGroup, ListingRow, StateGlyph } from "@compozy/ui";
import { AddressField } from "@/systems/browser/components/browser-start-address";
import { QuickLinks } from "@/systems/browser/components/browser-start-links";
import type { StartLink } from "@/systems/browser/components/browser-start-page";
import { startFixture } from "@/systems/browser/mocks/browser-start";

import type { Browser } from "../browser-ux-shared/hooks/use-browser";
import { GroupName } from "../browser-ux-shared/group-name";
import { hostOf, type Page, type PageGroup } from "../browser-ux-shared/model";
import { SiteIcon } from "../browser-ux-shared/site-icon";

function TabRow({
  page,
  browser,
  onClose,
}: {
  page: Page;
  browser: Browser;
  onClose?: () => void;
}) {
  return (
    <ListingRow className="group/tab relative h-13 py-1">
      <ListingRow.Icon>
        <span className={page.asleep ? "opacity-45 grayscale" : undefined}>
          <SiteIcon site={page.site} />
        </span>
      </ListingRow.Icon>
      <ListingRow.Main>
        <ListingRow.Title className="block">
          <Button
            variant="ghost"
            className="h-auto max-w-full p-0 after:absolute after:inset-0 hover:bg-transparent"
            onClick={() => browser.select(page.id)}
          >
            <span className="truncate">{page.title}</span>
          </Button>
        </ListingRow.Title>
        <ListingRow.Description>
          {[hostOf(page.url), page.asleep && "Asleep"].filter(Boolean).join(" · ")}
        </ListingRow.Description>
      </ListingRow.Main>
      <ListingRow.Trail className="relative flex items-center gap-2">
        {page.acting ? <StateGlyph size="sm" state="running" label="In use" /> : null}
        {onClose ? (
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label={`Close ${page.title}`}
            className="opacity-0 group-focus-within/tab:opacity-100 group-hover/tab:opacity-100 [@media(hover:none)]:opacity-100"
            onClick={onClose}
          >
            <X />
          </Button>
        ) : null}
      </ListingRow.Trail>
    </ListingRow>
  );
}

function SignInRow({ page, group, browser }: { page: Page; group?: PageGroup; browser: Browser }) {
  return (
    <ListingRow interactive={false} className="flex-nowrap bg-attn-tint">
      <ListingRow.Icon>
        <KeyRound className="size-4 text-attn" />
      </ListingRow.Icon>
      <ListingRow.Main>
        <ListingRow.Title className="whitespace-normal">
          {group?.name ?? "An agent"} needs you to sign in
        </ListingRow.Title>
        <ListingRow.Description>{hostOf(page.url)}</ListingRow.Description>
      </ListingRow.Main>
      <ListingRow.Trail>
        <Button size="sm" onClick={() => browser.select(page.id)}>
          Open tab
        </Button>
      </ListingRow.Trail>
    </ListingRow>
  );
}

export interface StartPageProps {
  browser: Browser;
  servers: readonly StartLink[];
  recent: readonly StartLink[];
  readOnly?: boolean;
  /** Pages that refuse to close, to show the partial result of Close all. */
  stuck?: readonly string[];
  failed?: number;
}

export function StartPage({ browser, servers, recent, readOnly, stuck, failed }: StartPageProps) {
  const [input, setInput] = useState("");
  const [failures, setFailures] = useState(failed ?? 0);
  const pages = browser.order.filter(page => page.site !== "start");
  const waiting = pages.filter(page => page.needsYou);
  const idle = pages.filter(page => page.asleep);
  const sections = [undefined, ...browser.groups].map(group => ({
    group,
    pages: pages.filter(page => page.groupId === group?.id),
  }));
  const closeAll = (items: readonly Page[]) => {
    const ids = items.map(page => page.id);
    const refused = new Set(stuck);
    const closing = ids.filter(id => !refused.has(id));
    browser.close(closing);
    setFailures(ids.length - closing.length);
  };
  const open = (url: string) => browser.open({ title: hostOf(url), url, site: "store" });
  return (
    <div className="min-h-0 flex-1 overflow-y-auto bg-canvas [container-type:size]">
      <div
        className="mx-auto flex w-full max-w-3xl flex-col gap-8 px-6 py-10"
        style={{ paddingTop: pages.length === 0 ? "18cqh" : undefined }}
      >
        <AddressField
          {...startFixture("empty", readOnly)}
          servers={[...servers]}
          recent={[...recent]}
          focused={false}
          input={input}
          onInput={setInput}
          onOpen={open}
        />
        {waiting.length > 0 ? (
          <ListGroup label="Needs you" count={waiting.length}>
            {waiting.map(page => (
              <SignInRow
                key={page.id}
                page={page}
                group={browser.groups.find(group => group.id === page.groupId)}
                browser={browser}
              />
            ))}
          </ListGroup>
        ) : null}
        {pages.length > 1 && !readOnly ? (
          <div className="-mb-5 flex items-center gap-1 pl-4">
            <h2 className="flex-1 text-small-body font-medium text-fg">{pages.length} open tabs</h2>
            {idle.length > 0 ? (
              <Button size="sm" variant="ghost" onClick={() => closeAll(idle)}>
                Close idle tabs
              </Button>
            ) : null}
            <Button size="sm" variant="ghost" onClick={() => closeAll(pages)}>
              Close all
            </Button>
          </div>
        ) : null}
        {failures > 0 ? (
          <Alert variant="warning">
            <AlertTitle>
              {failures === 1 ? "1 tab could not close." : `${failures} tabs could not close.`}
            </AlertTitle>
          </Alert>
        ) : null}
        {sections.map(section =>
          section.pages.length > 0 ? (
            <ListGroup
              key={section.group?.id ?? "own"}
              label={section.group ? <GroupName group={section.group} /> : "Your tabs"}
              count={section.pages.length}
            >
              {section.pages.map(page => (
                <TabRow
                  key={page.id}
                  page={page}
                  browser={browser}
                  onClose={readOnly ? undefined : () => closeAll([page])}
                />
              ))}
            </ListGroup>
          ) : null
        )}
        {readOnly ? null : (
          <>
            <QuickLinks icon={ServerIcon} title="Dev servers" links={[...servers]} onOpen={open} />
            <QuickLinks icon={History} title="Recent" links={[...recent]} onOpen={open} />
          </>
        )}
        {pages.length + servers.length + recent.length === 0 ? (
          <p className="text-center text-small-body text-muted-foreground">
            Open a page, or let an agent open one.
          </p>
        ) : null}
      </div>
    </div>
  );
}
