import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { Button, Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";
import { Eye, Hourglass, MousePointerClick, UserRound, type LucideIcon } from "@compozy/ui/icons";
import type { BrowserChipProps, BrowserChipState } from "../hooks/use-browser-control-state";

const looks: Record<BrowserChipState, { icon: LucideIcon; ink?: string }> = {
  agent: { icon: MousePointerClick, ink: "text-info" },
  you: { icon: UserRound },
  transfer: { icon: Hourglass },
  viewer: { icon: Eye },
};

function waitingText(waiting: readonly string[], locale: Locale) {
  const [agent] = waiting;
  if (!agent) return undefined;
  return waiting.length === 1
    ? m.browser_agent_is_waiting({ agent }, { locale })
    : m.browser_count_agents_are_waiting(
        { count: waiting.length.toLocaleString(locale) },
        { locale }
      );
}

/** `label` is the short text of the chip. `lead` and `more` are the full sentences. */
function chipText(
  { state, agent, waiting = [], passive, otherPerson, detail }: BrowserChipProps,
  locale: Locale
): { label: string; lead: string; more?: string } {
  switch (state) {
    case "agent":
      return {
        label: agent,
        lead: m.browser_agent_uses_this_page({ agent }, { locale }),
        more: passive ? m.browser_you_can_scroll_find_zoom_and_copy({}, { locale }) : undefined,
      };
    case "you":
      return {
        label: m.browser_control_is_yours({}, { locale }),
        lead: m.browser_you_have_control({}, { locale }),
        more: waitingText(waiting, locale),
      };
    case "transfer":
      return {
        label: detail ?? m.browser_control_is_moving({}, { locale }),
        lead: detail ?? m.browser_transferring_control({}, { locale }),
      };
    case "viewer":
      return otherPerson
        ? {
            label: m.browser_another_person_drives({}, { locale }),
            lead: m.browser_you_can_view_this_page_only({}, { locale }),
            more: m.browser_another_person_is_driving({}, { locale }),
          }
        : {
            label: m.browser_view_only({}, { locale }),
            lead: m.browser_you_can_view_this_page_only({}, { locale }),
          };
  }
}

/**
 * Who has control of the page, in the toolbar, so a change of control does not move the page. The
 * region stays mounted without a chip, so a reader hears the first change too.
 */
export function BrowserControlChip({ chip }: { chip?: BrowserChipProps }) {
  const locale = useLocale();
  const text = chip && chipText(chip, locale);
  return (
    <>
      <span role="status" className="sr-only">
        {text && <span>{text.lead}</span>}
        {text?.more && (
          <>
            {" "}
            <span>{text.more}</span>
          </>
        )}
      </span>
      {chip && text && <ChipBody chip={chip} text={text} />}
    </>
  );
}

function ChipBody({ chip, text }: { chip: BrowserChipProps; text: ReturnType<typeof chipText> }) {
  const locale = useLocale();
  const { state, waiting = [], pending, onAction } = chip;
  const { icon: Icon, ink } = looks[state];
  const sentence = [text.lead, text.more].filter(Boolean).join(" ");
  const action = {
    agent: m.browser_take_control,
    you: m.browser_return_to_agent,
    transfer: undefined,
    viewer: undefined,
  }[state];
  return (
    <div data-slot="browser-control-chip" className="flex shrink-0 items-center gap-1">
      <Tooltip>
        <TooltipTrigger
          render={
            <span
              role="img"
              aria-label={sentence}
              tabIndex={0}
              className={cn(
                "flex h-button-sm items-center gap-1.5 rounded-md px-2 text-small-body text-muted-foreground outline-none focus-visible:shadow-focus-ring",
                state === "agent" && "bg-info-tint text-fg",
                // The return action already says who has control, so a narrow bar needs no mark.
                state === "you" && waiting.length === 0 && "@max-md/browser-bar:hidden"
              )}
            />
          }
        >
          <Icon aria-hidden="true" className={cn("size-3.5 shrink-0", ink)} />
          <span className="hidden max-w-28 truncate @xl/browser-bar:inline @3xl/browser-bar:max-w-48">
            {text.label}
          </span>
          {state === "you" && waiting.length > 0 && (
            <span className="shrink-0 tabular-nums">
              {m.browser_count_waiting(
                { count: waiting.length.toLocaleString(locale) },
                { locale }
              )}
            </span>
          )}
        </TooltipTrigger>
        <TooltipContent className="max-w-80 text-wrap wrap-anywhere">{sentence}</TooltipContent>
      </Tooltip>
      {action && onAction && (
        <Button
          size="sm"
          variant={state === "agent" ? "primary" : "secondary"}
          disabled={pending}
          onClick={onAction}
        >
          {action({}, { locale })}
        </Button>
      )}
    </div>
  );
}
