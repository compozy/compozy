import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import { useMergedRefs } from "@base-ui/utils/useMergedRefs";
import * as React from "react";

import { ChevronsUpDown, XIcon } from "../../icons";
import { cn } from "../../lib/utils";
import { Command, CommandGroup, CommandInput } from "../command";
import { Popover, PopoverContent, PopoverTrigger } from "../popover";

type CommandSelectProps = React.ComponentProps<typeof Popover>;

interface CommandSelectTriggerProps extends Omit<
  React.ComponentProps<typeof PopoverTrigger>,
  "children"
> {
  children?: React.ReactNode;
  /**
   * Name of the field this trigger sets. The accessible name becomes this label and then the value
   * on the trigger. An `aria-label` hides the value, so keep it for a name that already has it.
   */
  fieldLabel?: string;
  icon?: React.ReactNode;
  label?: React.ReactNode;
  placeholder?: React.ReactNode;
  selected?: boolean;
  /** `quiet` has no field plate: for a picker inside a sentence, a composer or a chrome row. */
  variant?: "outline" | "quiet";
}

const TRIGGER_VARIANT = {
  outline:
    "border-line bg-canvas hover:border-line-strong focus-visible:border-line-strong disabled:border-line-soft disabled:bg-sunken disabled:text-disabled disabled:**:text-disabled aria-invalid:border-destructive data-popup-open:border-line-strong",
  quiet: "border-transparent bg-transparent disabled:opacity-50",
};

type CommandSelectShellProps = React.ComponentProps<typeof PopoverContent> & {
  commandProps?: React.ComponentProps<typeof Command>;
  inputProps?: React.ComponentProps<typeof CommandInput> & {
    "data-testid"?: string;
  };
  inputPlaceholder?: string;
};

type CommandSelectGroupProps = React.ComponentProps<typeof CommandGroup>;
type CommandSelectChipStripProps = React.ComponentProps<"div">;
type CommandSelectChipProps = React.ComponentProps<"button"> & {
  onRemove?: () => void;
};

function CommandSelect(props: CommandSelectProps) {
  return <Popover {...props} />;
}

function CommandSelectTrigger({
  "aria-label": ariaLabel,
  "aria-labelledby": ariaLabelledBy,
  children,
  className,
  fieldLabel,
  icon,
  id,
  label,
  placeholder,
  selected,
  type = "button",
  variant = "outline",
  ...props
}: CommandSelectTriggerProps) {
  const generatedId = React.useId();
  const triggerId = id ?? generatedId;
  const valueId = `${triggerId}-value`;
  const fieldId = fieldLabel ? triggerId : ariaLabelledBy;
  const content = children ?? (
    <span className="flex min-w-0 flex-1 items-center gap-2 text-left">
      {icon ? <span className="shrink-0 text-subtle">{icon}</span> : null}
      <span className={cn("truncate text-small-body", selected ? "text-fg" : "text-subtle")}>
        {label ?? placeholder}
      </span>
    </span>
  );

  return (
    <PopoverTrigger
      aria-label={fieldLabel ?? ariaLabel}
      aria-labelledby={fieldId ? `${fieldId} ${valueId}` : undefined}
      data-slot="command-select-trigger"
      id={triggerId}
      type={type}
      className={cn(
        "flex h-input w-full items-center justify-between gap-2 rounded-md border px-3 py-2 text-small-body text-fg transition-colors outline-none disabled:cursor-not-allowed focus-visible:outline-none focus-visible:shadow-focus-ring",
        TRIGGER_VARIANT[variant],
        className
      )}
      {...props}
    >
      {fieldId ? (
        <span className="contents" id={valueId}>
          {content}
        </span>
      ) : (
        content
      )}
      <ChevronsUpDown aria-hidden="true" className="size-4 shrink-0 text-subtle" />
    </PopoverTrigger>
  );
}

function CommandSelectShell({
  children,
  className,
  commandProps,
  inputProps,
  inputPlaceholder: providedInputPlaceholder,
  align = "start",
  initialFocus,
  ...props
}: CommandSelectShellProps) {
  const locale = useLocale();
  const inputPlaceholder =
    providedInputPlaceholder === undefined
      ? m.ui_controls_search({}, { locale })
      : providedInputPlaceholder;
  // The search field owns focus on open so typing and arrow keys reach the list.
  const inputRef = React.useRef<HTMLInputElement | null>(null);
  const mergedInputRef = useMergedRefs(inputRef, inputProps?.ref);
  return (
    <PopoverContent
      data-slot="command-select-shell"
      align={align}
      initialFocus={initialFocus ?? inputRef}
      className={cn("w-(--anchor-width) min-w-64 p-0", className)}
      {...props}
    >
      <Command {...commandProps}>
        <CommandInput placeholder={inputPlaceholder} {...inputProps} ref={mergedInputRef} />
        {children}
      </Command>
    </PopoverContent>
  );
}

function CommandSelectGroup(props: CommandSelectGroupProps) {
  return <CommandGroup data-slot="command-select-group" {...props} />;
}

function CommandSelectChipStrip({ className, ...props }: CommandSelectChipStripProps) {
  return (
    <div
      data-slot="command-select-chip-strip"
      className={cn("flex min-w-0 flex-wrap items-center gap-1.5", className)}
      {...props}
    />
  );
}

function CommandSelectChip({
  children,
  className,
  onClick,
  onRemove,
  type = "button",
  ...props
}: CommandSelectChipProps) {
  return (
    <button
      data-slot="command-select-chip"
      type={type}
      className={cn(
        "eyebrow inline-flex max-w-full items-center gap-1 rounded-pill bg-surface-2 px-2 py-0.5 text-muted-foreground",
        className
      )}
      onClick={event => {
        onClick?.(event);
        if (!event.defaultPrevented) onRemove?.();
      }}
      {...props}
    >
      <span className="truncate">{children}</span>
      {onRemove ? <XIcon aria-hidden="true" className="size-3 shrink-0" /> : null}
    </button>
  );
}

export {
  CommandSelect,
  CommandSelectTrigger,
  CommandSelectShell,
  CommandSelectGroup,
  CommandSelectChipStrip,
  CommandSelectChip,
};
export type {
  CommandSelectProps,
  CommandSelectTriggerProps,
  CommandSelectShellProps,
  CommandSelectGroupProps,
  CommandSelectChipStripProps,
  CommandSelectChipProps,
};
