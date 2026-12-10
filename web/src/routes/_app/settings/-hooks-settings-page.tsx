import { useSettingsHooksPage } from "@/systems/settings/hooks/use-settings-hooks-page";
import { SettingsPageFrame, SettingsPageState, useSettingsTopbar } from "@/systems/settings";

import { HooksSection } from "./-hooks-section";

export function HooksSettingsPage() {
  const page = useSettingsHooksPage();
  useSettingsTopbar();
  if (page.isLoading) return <SettingsPageState slug="hooks" state="loading" />;
  if (page.error || !page.envelope)
    return (
      <SettingsPageState error={page.error} onRetry={page.handleRetry} slug="hooks" state="error" />
    );

  const meta =
    page.hooksCounts.total === 0 && page.hooksCounts.retired > 0
      ? [
          {
            key: "hooks-retired",
            content: (
              <span>
                <span className="font-medium text-muted-foreground">
                  {page.hooksCounts.retired}
                </span>{" "}
                retired
              </span>
            ),
          },
        ]
      : [
          {
            key: "hooks",
            content: (
              <span>
                <span className="font-medium text-muted-foreground">
                  {page.hooksCounts.enabled}
                </span>{" "}
                of {page.hooksCounts.total} hooks enabled
                {page.hooksCounts.retired > 0 ? ` · ${page.hooksCounts.retired} retired` : ""}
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
