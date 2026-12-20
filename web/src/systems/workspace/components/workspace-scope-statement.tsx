import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/workspace";
import { cn } from "@compozy/ui";

import type { DestinationKind } from "../lib/workspace-scope-copy";

export type WorkspaceScopeStatementVariant = "chip" | "note";
export type WorkspaceScopeStatementKind = "create" | "install" | "session" | "edit" | "subscribe";

export interface WorkspaceScopeStatementProps extends React.ComponentProps<"span"> {
  variant: WorkspaceScopeStatementVariant;
  /** `user` lands outside any project. */
  scope: DestinationKind;
  destination: string;
  kind: WorkspaceScopeStatementKind;
  /** Session root or operator-home path. */
  root?: string;
}

function statementParts(
  kind: WorkspaceScopeStatementKind,
  isUser: boolean,
  root: string | undefined,
  locale: Locale = getLocale()
): { prefix: string; suffix: string } {
  switch (kind) {
    case "install":
      return {
        prefix: isUser
          ? m.workspace_installs_at({}, { locale })
          : m.workspace_installs_to({}, { locale }),
        suffix: isUser ? m.workspace_available_in_every_project({}, { locale }) : ".",
      };
    case "session":
      return {
        prefix: m.workspace_runs_in({}, { locale }),
        suffix: root && root.length > 0 ? ` — ${root}` : "",
      };
    case "edit":
      return { prefix: m.workspace_lives_in({}, { locale }), suffix: "" };
    case "subscribe":
      return {
        prefix: isUser
          ? m.workspace_subscribes_at({}, { locale })
          : m.workspace_subscribes_in({}, { locale }),
        suffix: isUser ? m.workspace_available_in_every_project({}, { locale }) : ".",
      };
    default:
      return { prefix: m.workspace_creates_in({}, { locale }), suffix: "." };
  }
}

/**
 * Read-only landing statement. Scope changes happen at the menubar — this
 * never opens a picker.
 */
export function WorkspaceScopeStatement({
  variant,
  scope,
  destination,
  kind,
  root,
  className,
  ref,
  ...props
}: WorkspaceScopeStatementProps) {
  const locale = useLocale();

  const { prefix, suffix } = statementParts(kind, scope === "user", root, locale);
  const chip = variant === "chip";
  const text = (
    <>
      {prefix}
      <span className="font-medium text-fg">{destination}</span>
      {chip && suffix === "." ? null : suffix}
    </>
  );

  return (
    <span
      {...props}
      ref={ref}
      className={cn(
        chip
          ? "inline-block min-h-7 max-w-full wrap-anywhere rounded-md py-1.5 bg-surface-2 px-2.5 align-middle text-form-hint leading-4 text-muted-foreground"
          : "wrap-anywhere text-form-hint text-muted-foreground",
        className
      )}
      data-slot="workspace-scope-statement"
      data-testid="workspace-scope-statement"
      data-variant={variant}
    >
      {text}
    </span>
  );
}
