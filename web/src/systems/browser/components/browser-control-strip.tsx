import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { Button, cn } from "@compozy/ui";
import { Eye, Lock, MousePointerClick, type LucideIcon } from "@compozy/ui/icons";

export type BrowserStripState =
  | "idle"
  | "dormant"
  | "agent"
  | "you"
  | "login"
  | "devtools"
  | "transfer"
  | "viewer";
export interface BrowserStripProps {
  state: BrowserStripState;
  /** The agent that has control, or that asks for a sign-in. */
  agent: string;
  /** Agents with a call that waits for control. */
  waiting?: readonly string[];
  /** The operator can scroll, find, zoom and copy while the agent has control. */
  passive?: boolean;
  detail?: string;
  host?: string;
  pending?: boolean;
  onAction?: () => void;
  onCancel?: () => void;
}

const looks: Partial<
  Record<BrowserStripState, { icon?: LucideIcon; ink?: string; surface?: string }>
> = {
  agent: { icon: MousePointerClick, ink: "text-info", surface: "bg-info-tint" },
  login: { icon: Lock, ink: "text-attn", surface: "bg-attn-tint" },
  viewer: { icon: Eye, ink: "text-subtle" },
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

function stripText(
  { state, agent, waiting = [], passive, detail, host }: BrowserStripProps,
  locale: Locale
): { lead: string; more?: string } {
  switch (state) {
    case "agent":
      return {
        lead: m.browser_agent_uses_this_page({ agent }, { locale }),
        more: passive ? m.browser_you_can_scroll_find_zoom_and_copy({}, { locale }) : detail,
      };
    case "you":
      return {
        lead: m.browser_you_have_control({}, { locale }),
        more: waitingText(waiting, locale),
      };
    case "login":
      return {
        lead: host
          ? m.browser_agent_needs_you_to_sign_in_to_host({ agent, host }, { locale })
          : m.browser_agent_needs_you_to_sign_in({ agent }, { locale }),
        more: detail,
      };
    case "devtools":
      return { lead: m.browser_devtools_is_open_agents_are_paused({}, { locale }), more: detail };
    case "transfer":
      return { lead: detail ?? m.browser_transferring_control({}, { locale }) };
    case "viewer":
      return { lead: m.browser_you_can_view_this_page_only({}, { locale }), more: detail };
    default:
      return { lead: m.browser_dormant({}, { locale }), more: detail };
  }
}

/** Who has control of the page. The strip shows only on a page that an agent used. */
export function BrowserControlStrip(props: BrowserStripProps) {
  const locale = useLocale();

  const { state } = props;
  if (state === "idle") return null;
  const { icon: Icon, ink, surface = "bg-sunken" } = looks[state] ?? {};
  const { lead, more } = stripText(props, locale);
  const quiet = state === "dormant" || state === "viewer";
  return (
    <div
      className={cn(
        "flex min-h-10 shrink-0 flex-wrap items-center gap-2 border-b border-line px-3 py-1.5 text-small-body",
        surface
      )}
    >
      {Icon && <Icon aria-hidden="true" className={cn("size-4 shrink-0", ink)} />}
      <p role="status" className="min-w-0 flex-1 wrap-anywhere">
        <span className={quiet ? "text-muted-foreground" : "font-medium"}>{lead}</span>
        {more && <span className="text-muted-foreground"> {more}</span>}
      </p>
      <StripActions {...props} />
    </div>
  );
}

function StripActions({ state, pending, onAction, onCancel }: BrowserStripProps) {
  const locale = useLocale();

  const action = {
    agent: m.browser_take_control,
    you: m.browser_return_to_agent,
    login: m.browser_done_signing_in,
    devtools: m.browser_close_devtools,
    idle: undefined,
    dormant: undefined,
    transfer: undefined,
    viewer: undefined,
  }[state];
  return (
    <>
      {state === "login" && onCancel && (
        <Button variant="ghost" size="sm" disabled={pending} onClick={onCancel}>
          {m.browser_decline({}, { locale })}
        </Button>
      )}
      {action && onAction && (
        <Button
          size="sm"
          variant={state === "agent" || state === "login" ? "primary" : "secondary"}
          disabled={pending}
          onClick={onAction}
        >
          {action({}, { locale })}
        </Button>
      )}
    </>
  );
}
