import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { ArrowUpRight, CircleCheck } from "@compozy/ui/icons";
import { type ReactNode, useState } from "react";

import { Button, cn, Disclosure, Spinner, Textarea } from "@compozy/ui";

import { isAbsoluteMCPRedirectURL } from "../../lib/mcp-authorize-model";

type StepStatus = "done" | "current" | "todo";

interface Step {
  status: StepStatus;
  title: string;
  caption?: string;
  action?: ReactNode;
}

function StepIndicator({ status }: { status: StepStatus }) {
  if (status === "done") {
    return <CircleCheck aria-hidden="true" className="size-4.5 text-success" />;
  }
  if (status === "current") {
    return (
      <span className="flex size-4.5 items-center justify-center rounded-full bg-surface-2 text-fg">
        <Spinner className="size-3" />
      </span>
    );
  }
  return (
    <span className="flex size-4.5 items-center justify-center">
      <span className="size-2 rounded-full bg-faint/50" />
    </span>
  );
}

/** Where the attempt is: preparing the sign-in page, waiting on the person, or finishing. */
export type MCPSignInStage = "starting" | "waiting" | "finishing";

function OpenAgain({ label, onOpenAgain }: { label: string; onOpenAgain?: () => void }) {
  if (!onOpenAgain) return undefined;
  return (
    <Button
      type="button"
      size="xs"
      variant="link"
      className="h-auto px-0"
      onClick={onOpenAgain}
      data-testid="mcp-sign-in-open-again"
    >
      {label}
      <ArrowUpRight data-icon="inline-end" />
    </Button>
  );
}

function automaticSteps(
  stage: MCPSignInStage,
  onOpenAgain?: () => void,
  locale: Locale = getLocale()
): Step[] {
  const starting = stage === "starting";
  return [
    starting
      ? { status: "current", title: m.settings_mcp_opening_the_sign_in_page({}, { locale }) }
      : {
          status: "done",
          title: m.settings_mcp_sign_in_page_opened({}, { locale }),
          action: (
            <OpenAgain
              label={m.settings_mcp_open_again({}, { locale })}
              onOpenAgain={onOpenAgain}
            />
          ),
        },
    {
      status: starting ? "todo" : "current",
      title: m.settings_mcp_sign_in_and_allow_access({}, { locale }),
      caption: starting ? undefined : m.settings_mcp_finish_it_in_your_browser({}, { locale }),
    },
    {
      status: "todo",
      title: m.settings_mcp_back_here_by_itself({}, { locale }),
      caption: m.settings_mcp_no_need_to_copy_anything({}, { locale }),
    },
  ];
}

function manualSteps(
  stage: MCPSignInStage,
  onOpenAgain?: () => void,
  locale: Locale = getLocale()
): Step[] {
  if (stage === "starting") {
    return [
      { status: "current", title: m.settings_mcp_getting_a_sign_in_link({}, { locale }) },
      { status: "todo", title: m.settings_mcp_sign_in_on_the_other_computer({}, { locale }) },
      { status: "todo", title: m.settings_mcp_paste_the_address_it_lands_on({}, { locale }) },
    ];
  }
  const finishing = stage === "finishing";
  return [
    {
      status: "done",
      title: m.settings_mcp_sign_in_link_ready({}, { locale }),
      action: (
        <OpenAgain label={m.settings_mcp_open_link({}, { locale })} onOpenAgain={onOpenAgain} />
      ),
    },
    finishing
      ? { status: "done", title: m.settings_mcp_signed_in_on_the_other_computer({}, { locale }) }
      : {
          status: "current",
          title: m.settings_mcp_sign_in_on_the_other_computer({}, { locale }),
          caption: m.settings_mcp_copy_the_link_and_open_it_there({}, { locale }),
        },
    finishing
      ? { status: "current", title: m.settings_mcp_finishing_sign_in({}, { locale }) }
      : {
          status: "todo",
          title: m.settings_mcp_paste_the_address_it_lands_on({}, { locale }),
          caption: m.settings_mcp_below_when_its_there({}, { locale }),
        },
  ];
}

/**
 * Three plain steps that show where the person is in the sign-in: in this browser by itself, or
 * (`manual`) on another computer, finished by pasting the address the browser lands on.
 */
export function MCPSignInSteps({
  stage,
  variant = "automatic",
  onOpenAgain,
}: {
  stage: MCPSignInStage;
  variant?: "automatic" | "manual";
  /** Reopens the sign-in page; absent until the page has an address. */
  onOpenAgain?: () => void;
}) {
  const locale = useLocale();

  const steps =
    variant === "manual"
      ? manualSteps(stage, onOpenAgain, locale)
      : automaticSteps(stage, onOpenAgain, locale);
  return (
    <ol className="flex flex-col" data-testid="mcp-sign-in-steps" data-variant={variant}>
      {steps.map((step, index) => (
        <li key={step.title} className="relative flex gap-3 pb-3 last:pb-0">
          {index < steps.length - 1 ? (
            <span
              aria-hidden="true"
              className="absolute top-5.5 bottom-1 start-[8.5px] w-px bg-line"
            />
          ) : null}
          <span className="relative mt-px shrink-0">
            <StepIndicator status={step.status} />
          </span>
          <div className="flex min-w-0 flex-1 flex-col gap-0.5">
            <span className="flex flex-wrap items-center justify-between gap-2">
              <span
                aria-current={step.status === "current" ? "step" : undefined}
                className={cn(
                  "text-small-body",
                  step.status === "current" && "font-medium text-fg-strong",
                  step.status === "done" && "text-muted-foreground",
                  step.status === "todo" && "text-faint"
                )}
              >
                {step.title}
              </span>
              {step.action}
            </span>
            {step.caption ? (
              <span className="text-form-hint wrap-anywhere text-muted-foreground">
                {step.caption}
              </span>
            ) : null}
          </div>
        </li>
      ))}
    </ol>
  );
}

export interface MCPSignInPasteFallbackProps {
  /** The panel already takes a pasted address (manual sign-in, or a finish that failed). */
  accepting: boolean;
  /** The pasted address is being exchanged. */
  finishing: boolean;
  /** A manual sign-in is still being prepared. */
  preparing: boolean;
  /** Asks for a sign-in that finishes by pasting the address; opening the fold only reveals it. */
  onRequest: () => void;
  onSubmit: (value: string) => void;
}

/**
 * "Signing in on another computer?": folded until someone needs it, and opening it only reveals
 * it. Inside, "Get a sign-in link" starts a sign-in that finishes by pasting; the browser's address
 * after sign-in, pasted whole, then finishes it.
 */
export function MCPSignInPasteFallback({
  accepting,
  finishing,
  preparing,
  onRequest,
  onSubmit,
}: MCPSignInPasteFallbackProps) {
  const locale = useLocale();

  const [open, setOpen] = useState(accepting || preparing);
  const [value, setValue] = useState("");
  const ready = accepting && isAbsoluteMCPRedirectURL(value);
  return (
    <Disclosure
      open={open}
      onOpenChange={setOpen}
      label={m.settings_mcp_signing_in_on_another_computer({}, { locale })}
      triggerProps={{ "data-testid": "mcp-sign-in-paste-toggle" }}
    >
      {accepting || preparing ? (
        <div className="flex flex-col gap-2" data-testid="mcp-sign-in-paste">
          <p className="text-meta text-muted-foreground">
            {m.settings_mcp_when_the_browser_lands_on_a_page_that({}, { locale })}
          </p>
          <Textarea
            variant="mono"
            rows={2}
            aria-label={m.settings_mcp_address_after_sign_in({}, { locale })}
            placeholder="http://127.0.0.1:…/callback?code=…"
            value={value}
            disabled={!accepting || finishing}
            onChange={event => setValue(event.target.value)}
            className="min-h-0 resize-none text-meta"
            data-testid="mcp-sign-in-paste-input"
          />
          <Button
            type="button"
            size="sm"
            disabled={!ready || finishing}
            className="self-end"
            onClick={() => onSubmit(value)}
            data-testid="mcp-sign-in-paste-submit"
          >
            {finishing || preparing ? <Spinner className="size-3.5" /> : null}
            {finishing
              ? m.settings_mcp_finishing({}, { locale })
              : m.settings_mcp_finish_sign_in({}, { locale })}
          </Button>
        </div>
      ) : (
        <div className="flex flex-col gap-2" data-testid="mcp-sign-in-paste">
          <p className="text-meta text-muted-foreground">
            {m.settings_mcp_get_a_link_to_open_on_the_other({}, { locale })}
          </p>
          <Button
            type="button"
            size="sm"
            variant="secondary"
            className="self-start"
            onClick={onRequest}
            data-testid="mcp-sign-in-manual-start"
          >
            {m.settings_mcp_get_a_sign_in_link({}, { locale })}
          </Button>
        </div>
      )}
    </Disclosure>
  );
}
