import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { StateGlyph } from "@compozy/ui";

import { displayedRemoteScopes, type ComputerFixture } from "../lib/remote-computers-types";

export function ComputerPermissionsPanel({ computer }: { computer: ComputerFixture }) {
  const locale = useLocale();

  const scopeOptions = displayedRemoteScopes(locale);
  const granted = new Set(computer.scopes);
  return (
    <div
      className="border-t border-line-soft bg-sunken/70 px-4 py-3 @xl/computer:ps-16"
      data-slot="computer-permissions-disclosure"
    >
      <div className="grid grid-cols-1 gap-x-6 gap-y-2 @lg/computer:grid-cols-2 @3xl/computer:grid-cols-3">
        {scopeOptions.map(item => {
          const allowed = granted.has(item.scope);
          return (
            <div className="flex items-center gap-2 text-meta" key={item.scope}>
              <StateGlyph size="sm" state={allowed ? "done" : "stopped"} />
              <span className={allowed ? "text-fg" : "text-muted-foreground"}>{item.label}</span>
              <span className="ms-auto shrink-0 text-eyebrow text-muted-foreground @lg/computer:ms-0">
                {allowed
                  ? m.computers_allowed_9({}, { locale })
                  : m.computers_not_granted({}, { locale })}
              </span>
            </div>
          );
        })}
      </div>
      <p className="mt-2.5 wrap-anywhere text-eyebrow text-muted-foreground">
        {m.computers_device_permissions({ computer: computer.name }, { locale })}
      </p>
    </div>
  );
}
