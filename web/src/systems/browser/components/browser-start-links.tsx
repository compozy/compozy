import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { Button, ListGroup, ListingRow, Pill } from "@compozy/ui";
import { browserLocation } from "../lib/browser-address";
import type { StartLink } from "./browser-start-page";
export function QuickLinks({
  title,
  icon: Icon,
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
        <ListingRow key={JSON.stringify([link.owner, link.url])} className="relative">
          <ListingRow.Icon>
            <Icon className="size-4" />
          </ListingRow.Icon>
          <ListingRow.Main>
            <ListingRow.Title className="block">
              <Button
                className="h-auto max-w-full p-0 after:absolute after:inset-0 hover:bg-transparent"
                variant="ghost"
                onClick={() => (link.owner ? onOpen(link.url, link.owner) : onOpen(link.url))}
              >
                <span className="truncate">{link.title}</span>
              </Button>
            </ListingRow.Title>
            <ListingRow.Description>{browserLocation(link.url).path}</ListingRow.Description>
          </ListingRow.Main>
          <ListingRow.Trail className="max-w-40 truncate text-meta text-muted-foreground">
            {link.project && <Pill size="xs">{link.project}</Pill>}
            {link.detail}
          </ListingRow.Trail>
        </ListingRow>
      ))}
      {onJournal && (
        <Button variant="ghost" size="sm" className="mt-2 self-start" onClick={onJournal}>
          {m.browser_show_all_in_journal({}, { locale })}
        </Button>
      )}
    </ListGroup>
  );
}
