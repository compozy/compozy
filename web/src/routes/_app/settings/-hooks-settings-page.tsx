import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { inlineMessage } from "@/lib/inline-message";
import { isSingular } from "@/lib/plural";
import { useSettingsHooksPage } from "@/systems/settings/hooks/use-settings-hooks-page";
import { SettingsPageFrame, SettingsPageState, useSettingsTopbar } from "@/systems/settings";

import { HooksSection } from "./-hooks-section";

export function HooksSettingsPage() {
  const locale = useLocale();

  const page = useSettingsHooksPage();
  useSettingsTopbar();
  if (page.isLoading) return <SettingsPageState slug="hooks" state="loading" />;
  if (page.error || !page.envelope)
    return (
      <SettingsPageState error={page.error} onRetry={page.handleRetry} slug="hooks" state="error" />
    );

  const { enabled, retired, total } = page.hooksCounts;
  const retiredText = (count: string) =>
    isSingular(retired, locale)
      ? m.web_routes_hooks_retired_one({ count }, { locale })
      : m.web_routes_hooks_retired_other({ count }, { locale });
  const meta =
    total === 0 && retired > 0
      ? [
          {
            key: "hooks-retired",
            content: (
              <span>
                {inlineMessage(
                  retiredText,
                  <span className="font-medium text-muted-foreground">{retired}</span>
                )}
              </span>
            ),
          },
        ]
      : [
          {
            key: "hooks",
            content: (
              <span>
                {inlineMessage(
                  count =>
                    isSingular(total, locale)
                      ? m.web_routes_hooks_enabled_of_total_one(
                          { enabled: count, total },
                          { locale }
                        )
                      : m.web_routes_hooks_enabled_of_total_other(
                          { enabled: count, total },
                          { locale }
                        ),
                  <span className="font-medium text-muted-foreground">{enabled}</span>
                )}
                {retired > 0 ? ` · ${retiredText(String(retired))}` : ""}
              </span>
            ),
          },
        ];

  return (
    <SettingsPageFrame meta={meta} restart={page.restart} slug="hooks">
      <HooksSection
        canMutate={page.canMutateHooks}
        catalogHooks={page.catalogHooks}
        hookError={page.hookError}
        hooks={page.hooks}
        onToggle={page.toggleHookEnabled}
        pendingHookName={page.pendingHookName}
      />
    </SettingsPageFrame>
  );
}
