import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { useNavigate } from "@tanstack/react-router";
import { CircleAlert } from "@compozy/ui/icons";

import { Alert, AlertActions, AlertTitle, Button } from "@compozy/ui";

import type { ExtensionUnmetDependency } from "@/systems/extensions";

const actionLabelForLocale = (locale = getLocale()): Record<string, string> => ({
  disabled: m.marketplace_turn_on({}, { locale }),
  version_unmet: m.marketplace_update({}, { locale }),
});

/**
 * A dependency this instance no longer resolves (removed or turned off with force, or too old).
 * The action routes to that extension: browse to install it, or Installed to turn it on or update.
 */
export function MarketplaceExtensionDependencyNotice({
  dependencies,
}: {
  dependencies: readonly ExtensionUnmetDependency[];
}) {
  const locale = useLocale();

  const navigate = useNavigate();
  const openDependency = (dependency: ExtensionUnmetDependency) =>
    void navigate({
      search: { q: dependency.name },
      to: dependency.state === "missing" ? "/marketplace" : "/marketplace/installed",
    });
  return dependencies.map(dependency => (
    <Alert
      data-testid={`marketplace-extension-dependency-notice-${dependency.name}`}
      key={dependency.name}
      role="status"
      variant="warning"
    >
      <CircleAlert aria-hidden="true" />
      <AlertTitle>
        {m.marketplace_missing_dependency({}, { locale })} {dependency.name}
      </AlertTitle>
      <AlertActions>
        <Button
          onClick={() => openDependency(dependency)}
          size="sm"
          type="button"
          variant="neutral"
        >
          {actionLabelForLocale(locale)[dependency.state] ?? m.marketplace_install({}, { locale })}
        </Button>
      </AlertActions>
    </Alert>
  ));
}
