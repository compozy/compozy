import { useId } from "react";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { Button, ListGroup, ListingRow, Pill } from "@compozy/ui";
import { browserLocation } from "../lib/browser-address";
import type { StartLink } from "./browser-start-page";
export function QuickLinks({
  title,
  icon,
  links,
  onOpen,
  onJournal,
}: {
  title: string;
  icon: React.ComponentType<{ className?: string }>;
  links: StartLink[];
  onOpen: (url: string, owner?: string) => void;
  onJournal?: () => void;
}) {
  const locale = useLocale();

  if (!links.length) return null;
  return (
    <ListGroup label={title}>
      {links.map(link => (
        <QuickLink
          key={JSON.stringify([link.owner, link.url])}
          icon={icon}
          link={link}
          onOpen={onOpen}
        />
      ))}
      {onJournal && (
        // The label starts at the inset of the rows.
        <Button variant="ghost" size="sm" className="ms-1.25 mt-2 self-start" onClick={onJournal}>
          {m.browser_show_all_in_journal({}, { locale })}
        </Button>
      )}
    </ListGroup>
  );
}

function QuickLink({
  icon: Icon,
  link,
  onOpen,
}: {
  icon: React.ComponentType<{ className?: string }>;
  link: StartLink;
  onOpen: (url: string, owner?: string) => void;
}) {
  const projectId = useId();
  const detailId = useId();
  const details = [link.project && projectId, link.detail && detailId].filter(Boolean).join(" ");
  return (
    <ListingRow className="relative">
      <ListingRow.Icon>
        <Icon className="size-4" />
      </ListingRow.Icon>
      <ListingRow.Main>
        <ListingRow.Name>
          <ListingRow.Title>
            <Button
              className="h-auto max-w-full p-0 after:absolute after:inset-0 hover:bg-transparent"
              variant="ghost"
              aria-describedby={details || undefined}
              onClick={() => (link.owner ? onOpen(link.url, link.owner) : onOpen(link.url))}
            >
              <span className="truncate">{link.title}</span>
            </Button>
          </ListingRow.Title>
          {link.project && (
            <Pill size="xs" className="min-w-0 shrink">
              <span id={projectId} className="truncate">
                {link.project}
              </span>
            </Pill>
          )}
        </ListingRow.Name>
        <ListingRow.Description>{browserLocation(link.url).path}</ListingRow.Description>
      </ListingRow.Main>
      <ListingRow.Trail className="max-w-40 text-meta text-muted-foreground">
        <span id={detailId} className="truncate">
          {link.detail}
        </span>
      </ListingRow.Trail>
    </ListingRow>
  );
}
