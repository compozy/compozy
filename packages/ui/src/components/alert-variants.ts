import { cva } from "class-variance-authority";

/**
 * Restrained operator alerts: a semantic tint, with the signal repeated on the
 * leading icon. The text carries no signal ink. `AlertTitle` and
 * `AlertDescription` own their ink, so a callsite can raise one line with a class.
 * Matches web/CLAUDE.md — signal palette is information, never solid semantic banners.
 */
const alertVariants = cva(
  [
    "group/alert relative grid w-full min-w-0 grid-cols-[minmax(0,1fr)] gap-x-2.5 gap-y-2 wrap-anywhere rounded-lg border border-transparent bg-surface-2",
    "px-3.5 py-3 text-start text-small-body text-fg",
    "has-data-[slot=alert-action]:relative has-data-[slot=alert-action]:pe-18",
    "has-[>svg]:grid-cols-[auto_minmax(0,1fr)]",
    "*:[svg]:row-span-full *:[svg]:translate-y-0.5 *:[svg:not([class*='size-'])]:size-3.5",
  ].join(" "),
  {
    variants: {
      variant: {
        default: "[&>svg]:text-subtle",
        neutral: "[&>svg]:text-subtle",
        destructive: "bg-destructive-tint [&>svg]:text-destructive",
        warning: "bg-warning-tint [&>svg]:text-warning",
        success: "bg-success-tint [&>svg]:text-success",
        info: "bg-info-tint [&>svg]:text-info",
        brand: "bg-brand-tint [&>svg]:text-brand",
      },
    },
    defaultVariants: {
      variant: "default",
    },
  }
);

export { alertVariants };
