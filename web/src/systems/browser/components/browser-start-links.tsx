import { Button, ListGroup, ListingRow } from "@compozy/ui";
import { History, ServerIcon } from "@compozy/ui/icons";
import { browserLocation } from "../lib/browser-address";
import type { StartLink } from "./browser-start-page";
export function QuickLinks({
  title,
  links,
  onOpen,
  onJournal,
}: {
  title: string;
  links: StartLink[];
  onOpen: (url: string) => void;
  onJournal?: () => void;
}) {
  if (!links.length) return null;
  return (
    <ListGroup label={title}>
      {links.map(link => (
        <ListingRow key={link.url} className="relative">
          <ListingRow.Icon>
            {onJournal ? <History className="size-4" /> : <ServerIcon className="size-4" />}
          </ListingRow.Icon>
          <ListingRow.Main>
            <ListingRow.Title className="block">
              <Button
                className="h-auto max-w-full p-0 after:absolute after:inset-0 hover:bg-transparent"
                variant="ghost"
                onClick={() => onOpen(link.url)}
              >
                <span className="truncate">{link.title}</span>
              </Button>
            </ListingRow.Title>
            <ListingRow.Description>{browserLocation(link.url).path}</ListingRow.Description>
          </ListingRow.Main>
          <ListingRow.Trail className="max-w-40 truncate text-meta text-muted-foreground">
            {link.detail}
          </ListingRow.Trail>
        </ListingRow>
      ))}
      {onJournal && (
        <Button variant="ghost" size="sm" className="mt-2 self-start" onClick={onJournal}>
          Show all in Journal
        </Button>
      )}
    </ListGroup>
  );
}
