import * as React from "react";

import { cn } from "../../lib/utils";

interface MetadataListProps extends React.ComponentProps<"dl"> {}
interface MetadataListTermProps extends React.ComponentProps<"dt"> {}
interface MetadataListValueProps extends React.ComponentProps<"dd"> {}
interface DataAttributes {
  [key: `data-${string}`]: string | number | boolean | undefined;
}
interface MetadataListRowProps extends React.ComponentProps<"div"> {
  label?: React.ReactNode;
  termProps?: MetadataListTermProps & DataAttributes;
  valueProps?: MetadataListValueProps & DataAttributes;
}

function MetadataListRoot({ className, ...props }: MetadataListProps) {
  return (
    <dl
      data-slot="metadata-list"
      className={cn("grid grid-cols-1 gap-x-3 gap-y-1.5", className)}
      {...props}
    />
  );
}

function MetadataListRow({
  label,
  termProps,
  valueProps,
  className,
  children,
  ...props
}: MetadataListRowProps) {
  if (label !== undefined && label !== null && label !== false) {
    const { className: termClassName, ...restTermProps } = termProps ?? {};
    const { className: valueClassName, ...restValueProps } = valueProps ?? {};
    return (
      <div
        data-slot="metadata-list-row"
        className={cn(
          "grid min-w-0 grid-cols-[min(40%,var(--width-kv-label))_minmax(0,1fr)] items-baseline gap-3",
          className
        )}
        {...props}
      >
        <MetadataListTerm className={termClassName} {...restTermProps}>
          {label}
        </MetadataListTerm>
        <MetadataListValue className={valueClassName} {...restValueProps}>
          {children}
        </MetadataListValue>
      </div>
    );
  }

  return (
    <div
      data-slot="metadata-list-row"
      className={cn("flex min-w-0 flex-wrap items-baseline gap-x-1.5 gap-y-0.5", className)}
      {...props}
    >
      {children}
    </div>
  );
}

function MetadataListTerm({ className, ...props }: MetadataListTermProps) {
  return (
    <dt
      data-slot="metadata-list-term"
      className={cn("eyebrow min-w-0 wrap-anywhere text-subtle", className)}
      {...props}
    />
  );
}

function MetadataListValue({ className, ...props }: MetadataListValueProps) {
  return (
    <dd
      data-slot="metadata-list-value"
      className={cn("min-w-0 wrap-anywhere text-small-body text-muted-foreground", className)}
      {...props}
    />
  );
}

const MetadataList = Object.assign(MetadataListRoot, {
  Row: MetadataListRow,
  Term: MetadataListTerm,
  Value: MetadataListValue,
});

export { MetadataList, MetadataListRoot, MetadataListRow, MetadataListTerm, MetadataListValue };
export type {
  MetadataListProps,
  MetadataListRowProps,
  MetadataListTermProps,
  MetadataListValueProps,
};
