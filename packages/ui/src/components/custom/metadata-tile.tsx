"use client";

import * as React from "react";

import { cn } from "../../lib/utils";
import { Eyebrow } from "./eyebrow";

type IconComponent = React.ComponentType<{ className?: string; size?: number }>;

export interface MetadataTileProps extends React.ComponentProps<"div"> {
  label: React.ReactNode;
  value: React.ReactNode;
  detail?: React.ReactNode;
  icon?: IconComponent;
}

function MetadataTile({
  label,
  value,
  detail,
  icon: Icon,
  className,
  ...props
}: MetadataTileProps) {
  return (
    <div
      data-slot="metadata-tile"
      className={cn("flex min-w-0 flex-col gap-1 rounded-lg bg-sunken px-3 py-2.5", className)}
      {...props}
    >
      <div data-slot="metadata-tile-head" className="flex min-w-0 items-center gap-1.5">
        {Icon ? (
          <Icon aria-hidden="true" className="size-3 shrink-0 text-muted-foreground" />
        ) : null}
        <Eyebrow
          data-slot="metadata-tile-label"
          className="min-w-0 wrap-anywhere text-muted-foreground"
        >
          {label}
        </Eyebrow>
      </div>
      <div
        data-slot="metadata-tile-value"
        className="wrap-anywhere text-small-body font-medium text-fg tabular-nums"
      >
        {value}
      </div>
      {detail ? (
        <p data-slot="metadata-tile-detail" className="wrap-anywhere text-form-hint text-subtle">
          {detail}
        </p>
      ) : null}
    </div>
  );
}

export { MetadataTile };
