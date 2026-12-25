/**
 * The session head's Browser button: `SessionPanelToggle`'s named form with two more marks. One
 * mark shows at a time, the operator's turn first, then an agent's work, then sound.
 */
import { Globe, Volume2 } from "@compozy/ui/icons";
import { Button, StateGlyph, Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import { loudestMark, type Page, type PageGroup } from "./model";

const MAX_COUNT = 99;

export interface BrowserToggleProps {
  pages: readonly Page[];
  groups: readonly PageGroup[];
  open: boolean;
  /** The count could not load: the button shows a dash instead of an old number. */
  unavailable?: boolean;
  onToggle: () => void;
}

function names(
  pages: readonly Page[],
  groups: readonly PageGroup[],
  test: (page: Page) => boolean
) {
  const ids = new Set(pages.flatMap(page => (test(page) ? [page.groupId] : [])));
  return groups.flatMap(group => (ids.has(group.id) ? [group.name] : []));
}

function join(list: readonly string[]): string {
  return list.length > 1 ? `${list.slice(0, -1).join(", ")} and ${list.at(-1)}` : (list[0] ?? "");
}

/** The sentences of the tooltip and the accessible name, the operator's turn first. */
function stateLines(
  pages: readonly Page[],
  groups: readonly PageGroup[],
  sound: boolean,
  unavailable?: boolean
): string[] {
  const waiting = names(pages, groups, page => Boolean(page.needsYou));
  const acting = names(pages, groups, page => Boolean(page.acting));
  return [
    waiting.length > 0 &&
      `${join(waiting)} ${waiting.length > 1 ? "need" : "needs"} you to sign in`,
    acting.length > 0 && `${join(acting)} ${acting.length > 1 ? "are" : "is"} browsing`,
    sound && "A tab plays sound",
    unavailable && "Tabs could not load",
  ].filter((line): line is string => Boolean(line));
}

function ToggleMark({ pages, sound }: { pages: readonly Page[]; sound: boolean }) {
  const mark = loudestMark(pages);
  if (mark) return <StateGlyph aria-hidden="true" size="sm" state={mark} />;
  return sound ? <Volume2 aria-hidden="true" className="size-3.5" /> : null;
}

export function BrowserToggle({ pages, groups, open, unavailable, onToggle }: BrowserToggleProps) {
  const count = unavailable ? 0 : pages.length;
  const sound = pages.some(page => page.sound === "playing");
  const lines = stateLines(pages, groups, sound, unavailable);
  const tabs = count > 0 ? `${count} ${count === 1 ? "tab" : "tabs"}` : "";
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size={count > 0 || unavailable ? "sm" : "icon-sm"}
            aria-label={["Browser", tabs, ...lines].filter(Boolean).join(", ")}
            aria-pressed={open}
            className={cn(unavailable && "text-muted-foreground")}
            onClick={onToggle}
          />
        }
      >
        <Globe aria-hidden="true" className="size-4" />
        {count > 0 ? (
          <span className="text-micro tabular-nums">{count > MAX_COUNT ? "99+" : count}</span>
        ) : null}
        {unavailable ? <span className="text-micro">–</span> : null}
        <ToggleMark pages={pages} sound={sound} />
      </TooltipTrigger>
      <TooltipContent side="bottom" className="block max-w-72 whitespace-normal">
        <p className="font-medium">Browser{tabs ? ` · ${tabs}` : ""}</p>
        {lines.map(line => (
          <p key={line} className="text-micro text-muted-foreground">
            {line}
          </p>
        ))}
      </TooltipContent>
    </Tooltip>
  );
}
