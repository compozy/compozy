"use client";
import type { Locale } from "@compozy/i18n";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import * as React from "react";

import type { LucideIcon } from "../../icons";
import { cn } from "../../lib/utils";
import { Eyebrow } from "./eyebrow";
import { HelpTip } from "./help-tip";

export interface FormSectionProps extends Omit<React.ComponentProps<"section">, "title"> {
  /** Section title, rendered at 13.5/600/-0.012em via the small-body token. */
  title: React.ReactNode;
  /** Optional leading icon, painted `--subtle` at 14 px with stroke 1.75. */
  icon?: LucideIcon;
  /** Optional end-aligned sentence-case eyebrow at 12 px (counts, status, hints). */
  rightLabel?: React.ReactNode;
  /**
   * Explanatory prose for the section, moved into a `HelpTip` beside the title.
   * Use `description` instead when the sentence reports runtime truth.
   */
  help?: React.ReactNode;
  /**
   * Visible line between the head and the body. Reserved for what the runtime
   * will do — catalog state, inherited defaults, irreversibility. Explanation
   * belongs in `help`.
   */
  description?: React.ReactNode;
  children: React.ReactNode;
}

/**
 * One titled block of a modal body or settings form.
 *
 * A hairline rule and top padding separate sections, without adding a card
 * surface or horizontal padding. Fields therefore align with the dialog body
 * gutter; the first section drops the rule.
 */
function FormSection({
  title,
  icon: Icon,
  rightLabel,
  help,
  description,
  className,
  children,
  ...props
}: FormSectionProps) {
  const locale = useLocale();
  return (
    <section
      data-slot="form-section"
      className={cn(
        "mt-7 flex min-w-0 flex-col border-t border-line pt-5.5 first:mt-0 first:border-t-0 first:pt-0",
        className
      )}
      {...props}
    >
      <header
        data-slot="form-section-head"
        className={cn(
          "flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1",
          description ? "mb-1" : "mb-3.5"
        )}
      >
        <div className="flex min-w-0 items-center gap-1.5">
          {Icon ? (
            <span
              aria-hidden="true"
              data-slot="form-section-icon"
              className="inline-flex size-3.5 shrink-0 items-center justify-center text-subtle"
            >
              <Icon width={14} height={14} />
            </span>
          ) : null}
          <h3
            data-slot="form-section-title"
            className="min-w-0 text-small-body wrap-anywhere font-semibold tracking-modal-title text-fg-strong"
          >
            {title}
          </h3>
          {help ? (
            <HelpTip
              label={m.ui_controls_about(
                { sectionHelpLabel: sectionHelpLabel(title, locale) },
                { locale }
              )}
            >
              {help}
            </HelpTip>
          ) : null}
        </div>
        {rightLabel ? (
          <Eyebrow
            data-slot="form-section-right-label"
            className="ms-auto min-w-0 text-end wrap-anywhere text-muted-foreground"
          >
            {rightLabel}
          </Eyebrow>
        ) : null}
      </header>
      {description ? (
        <p
          data-slot="form-section-description"
          className="mb-3.5 max-w-152 text-form-hint leading-normal wrap-anywhere text-pretty text-muted-foreground"
        >
          {description}
        </p>
      ) : null}
      <div data-slot="form-section-body" className="flex min-w-0 flex-col gap-4.5 [&>*+*]:mt-0">
        {children}
      </div>
    </section>
  );
}

/** Names the help trigger after its section when the title is plain text. */
function sectionHelpLabel(title: React.ReactNode, locale: Locale) {
  return typeof title === "string"
    ? title.toLowerCase().replace(/[?.]$/, "")
    : m.ui_controls_this_section({}, { locale });
}

export { FormSection };
