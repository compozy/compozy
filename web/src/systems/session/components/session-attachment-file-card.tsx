import { TriangleAlert } from "@compozy/ui/icons";
import type { ComponentProps } from "react";
import { Eyebrow } from "@compozy/ui";

import { cn } from "@/lib/utils";

export interface SessionAttachmentFileCardProps extends ComponentProps<"a"> {
  filename: string;
  extension: string;
  sizeLabel?: string;
  /** Shown in place of the size when the file is not available here, for example "Not copied". */
  unavailableLabel?: string;
}

/** Downloads non-image attachments without replacing the session or desktop window. */
export function SessionAttachmentFileCard({
  filename,
  extension,
  sizeLabel,
  unavailableLabel,
  className,
  title,
  ...props
}: SessionAttachmentFileCardProps) {
  const unavailable = unavailableLabel !== undefined;
  return (
    <a
      data-testid="user-message-attachment-file-card"
      aria-disabled={unavailable || undefined}
      data-unavailable={unavailable || undefined}
      title={title ?? (unavailable ? `${filename} · ${unavailableLabel}` : filename)}
      className={cn(
        "att-file flex min-h-9 max-w-60 shrink-0 items-center gap-2",
        "rounded-lg bg-surface-2",
        "pr-2.5 text-left text-fg",
        "transition-[background-color,box-shadow] duration-base ease-out",
        "hover:bg-selected hover:shadow-card",
        "focus-visible:shadow-focus-ring focus-visible:outline-none",
        unavailable && "cursor-default hover:bg-surface-2 hover:shadow-none",
        className
      )}
      {...props}
      href={unavailable ? undefined : props.href}
      download={unavailable ? undefined : filename}
      target="_blank"
      rel="noopener noreferrer"
    >
      <span
        aria-hidden="true"
        className={cn("grid size-9 shrink-0 place-items-center rounded-l-lg bg-sunken")}
      >
        <Eyebrow className="leading-none text-subtle">{extension}</Eyebrow>
      </span>
      <span className="flex min-w-0 flex-1 flex-col gap-px py-1">
        <span className="truncate text-small-body font-medium text-fg">{filename}</span>
        {unavailable ? (
          <span className="inline-flex items-center gap-1 text-micro font-medium text-warning">
            <TriangleAlert aria-hidden="true" className="size-3 shrink-0" />
            <span className="truncate">{unavailableLabel}</span>
          </span>
        ) : sizeLabel ? (
          <span className="font-mono text-micro text-faint tabular-nums">{sizeLabel}</span>
        ) : null}
      </span>
    </a>
  );
}
