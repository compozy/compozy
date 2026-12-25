"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import * as React from "react";

import { AlertTriangleIcon, CheckIcon, CopyIcon } from "../../icons";
import { cn } from "../../lib/utils";
import { writeClipboard } from "../../lib/write-clipboard";

export type MonoIdSize = "default" | "sm";

export interface MonoIdProps extends Omit<React.ComponentProps<"span">, "children"> {
  /**
   * Identifier value rendered bare (no Pill chrome). Lowercased by default; set
   * `preserveCase` for case-sensitive identifiers (e.g. `vault:` references).
   */
  value: string;
  /** Renders an inline 12 × 12 copy button next to the identifier, with a 24 × 24 target. */
  copy?: boolean;
  /** `default` = 10.5 px (`--text-mono-id`); `sm` = 10 px. */
  size?: MonoIdSize;
  /** Accessible label for the copy button when `copy` is true. */
  copyLabel?: string;
  /** Accessible label for the copy button when copied. */
  copiedLabel?: string;
  /**
   * Preserve the value's casing in both the rendered text and the copied
   * string. Default `false` lowercases (generic IDs); set `true` for
   * case-sensitive identifiers such as `vault:` references, whose bytes must
   * round-trip exactly.
   */
  preserveCase?: boolean;
}

type CopyState = "idle" | "copied" | "failed";

const COPY_FEEDBACK_MS = 1200;

const SIZE_CLASSNAME: Record<MonoIdSize, string> = {
  default: "text-mono-id",
  sm: "text-badge",
};

function MonoId({
  value,
  copy = false,
  size = "default",
  copyLabel: providedCopyLabel,
  copiedLabel: providedCopiedLabel,
  preserveCase = false,
  className,
  ...props
}: MonoIdProps) {
  const locale = useLocale();
  const copyLabel =
    providedCopyLabel === undefined
      ? m.ui_controls_copy_identifier({}, { locale })
      : providedCopyLabel;
  const copiedLabel =
    providedCopiedLabel === undefined ? m.ui_controls_copied({}, { locale }) : providedCopiedLabel;
  const text = preserveCase ? value : value.toLowerCase();
  return (
    <span
      data-slot="mono-id"
      data-size={size}
      className={cn(
        "inline-flex min-w-0 items-center gap-1 font-mono tracking-mono-id text-faint tabular-nums",
        SIZE_CLASSNAME[size],
        className
      )}
      {...props}
    >
      <span data-slot="mono-id-value" className="min-w-0 truncate">
        {text}
      </span>
      {copy ? (
        <MonoIdCopyButton value={text} copyLabel={copyLabel} copiedLabel={copiedLabel} />
      ) : null}
    </span>
  );
}

function MonoIdCopyButton({
  value,
  copyLabel,
  copiedLabel,
}: {
  value: string;
  copyLabel: string;
  copiedLabel: string;
}) {
  const locale = useLocale();
  const [copyState, setCopyState] = React.useState<CopyState>("idle");
  const timerRef = React.useRef<ReturnType<typeof setTimeout> | null>(null);

  React.useEffect(
    () => () => {
      if (timerRef.current) clearTimeout(timerRef.current);
    },
    []
  );

  const handleCopy = async () => {
    const copied = await writeClipboard(value);
    setCopyState(copied ? "copied" : "failed");
    if (timerRef.current) clearTimeout(timerRef.current);
    timerRef.current = setTimeout(() => setCopyState("idle"), COPY_FEEDBACK_MS);
  };

  const label =
    copyState === "copied"
      ? copiedLabel
      : copyState === "failed"
        ? m.ui_controls_copy_failed({}, { locale })
        : copyLabel;

  return (
    <button
      type="button"
      data-slot="mono-id-copy"
      data-copy-state={copyState}
      data-copied={copyState === "copied" ? "true" : undefined}
      aria-label={label}
      aria-live="polite"
      onClick={event => {
        event.preventDefault();
        void handleCopy();
      }}
      className="relative inline-flex size-3 shrink-0 items-center justify-center rounded-xs text-subtle transition-colors duration-base ease-out hover:bg-hover hover:text-fg after:absolute after:-inset-1.5 focus-visible:outline-none focus-visible:shadow-focus-ring"
    >
      {copyState === "copied" ? (
        <CheckIcon width={10} height={10} />
      ) : copyState === "failed" ? (
        <AlertTriangleIcon width={10} height={10} />
      ) : (
        <CopyIcon width={10} height={10} />
      )}
    </button>
  );
}

export { MonoId };
