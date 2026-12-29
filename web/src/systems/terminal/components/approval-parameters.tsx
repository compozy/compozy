import type { PermissionParameter } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { cn } from "@compozy/ui";
import { Lock } from "@compozy/ui/icons";

/**
 * The fields of a request that have no other place on the decision surface. The daemon protects
 * secret values, so a protected field shows its name and says why its value is absent.
 */
export function ApprovalParameters({ parameters }: { parameters: readonly PermissionParameter[] }) {
  const locale = useLocale();

  if (parameters.length === 0) return null;
  return (
    <dl
      aria-label={m.terminal_approval_parameters({}, { locale })}
      className="m-0 grid min-w-0 grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 font-mono text-eyebrow"
      data-testid="approval-parameters"
    >
      {parameters.map(parameter => (
        <div className="contents" key={parameter.name}>
          <dt className="text-subtle">{parameter.name}</dt>
          <dd className="m-0 min-w-0 wrap-anywhere whitespace-pre-wrap text-fg-2">
            {parameter.value}
            {parameter.protected ? (
              <span
                className={cn(
                  "inline-flex items-center gap-1 font-sans text-subtle",
                  parameter.value !== null && "ml-1.5"
                )}
              >
                <Lock aria-hidden="true" className="size-3" />
                {m.terminal_approval_protected({}, { locale })}
              </span>
            ) : null}
          </dd>
        </div>
      ))}
    </dl>
  );
}
