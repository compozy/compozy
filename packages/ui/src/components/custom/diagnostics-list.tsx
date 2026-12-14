"use client";

import { CircleAlert, Info, TriangleAlert } from "../../icons";

import { Alert, AlertDescription, AlertTitle } from "../alert";
import { cn } from "../../lib/utils";

/**
 * One daemon finding. The daemon's `DiagnosticItem` carries more (category,
 * freshness, evidence); a surface renders only what it needs, so the primitive
 * takes the fields it draws rather than the whole contract type.
 */
export interface DiagnosticListItem {
  id: string;
  /** The daemon's severity word: `ok`, `info`, `warn`, `error`, `critical`. */
  severity: string;
  title: string;
  message: string;
  /** A command the operator can run; drawn as code under the message. */
  suggested_command?: string | null;
}

export interface DiagnosticsListProps {
  items: readonly DiagnosticListItem[];
  className?: string;
  /** Accessible name of the list; the visible title of each finding carries its own. */
  "aria-label"?: string;
  /** Test hook for the list root. */
  "data-testid"?: string;
}

const SEVERITY_ICON = { destructive: CircleAlert, info: Info, warning: TriangleAlert } as const;

type DiagnosticTone = keyof typeof SEVERITY_ICON;

/**
 * The severity of a finding, as the surface shows it. `error` and `critical`
 * read as a failure, `info` as information, and everything else — `warn` and
 * `ok` alike — as a warning the operator should read but is not blocked by.
 */
function diagnosticTone(severity: string): DiagnosticTone {
  if (severity === "error" || severity === "critical") return "destructive";
  if (severity === "info") return "info";
  return "warning";
}

/**
 * Severity-toned findings (daemon diagnostics, trust warnings) as a stack of
 * `Alert`s. The icon carries the severity, so no severity word is repeated in
 * the row, and the finding's own title and message are the operator's text.
 *
 * One primitive for every surface that shows daemon findings, so a session's
 * diagnostics and a marketplace's trust warnings read the same way.
 */
export function DiagnosticsList({
  items,
  className,
  "aria-label": ariaLabel,
  "data-testid": testId,
}: DiagnosticsListProps) {
  if (items.length === 0) return null;
  return (
    <ul
      aria-label={ariaLabel}
      className={cn("flex flex-col gap-2", className)}
      data-testid={testId}
    >
      {items.map(item => {
        const tone = diagnosticTone(item.severity);
        const Icon = SEVERITY_ICON[tone];
        return (
          <li key={item.id}>
            <Alert data-severity={item.severity} role="note" variant={tone}>
              <Icon aria-hidden="true" />
              <AlertTitle>{item.title}</AlertTitle>
              <AlertDescription>
                <p>{item.message}</p>
                {item.suggested_command ? (
                  <code className="inline-flex rounded-sm bg-sunken px-2 py-1 font-mono text-form-hint text-fg">
                    {item.suggested_command}
                  </code>
                ) : null}
              </AlertDescription>
            </Alert>
          </li>
        );
      })}
    </ul>
  );
}
