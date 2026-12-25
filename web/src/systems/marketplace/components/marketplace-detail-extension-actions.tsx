import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { MoreHorizontal } from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  PropertyRow,
  Switch,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import { type ExtensionEntry, type ExtensionTrustFacts } from "@/systems/extensions";

interface MarketplaceDetailExtensionActionsProps {
  extension: ExtensionEntry;
  facts: ExtensionTrustFacts;
  onRequestProvenance: () => void;
  onRequestRemoval: () => void;
  onRequestSetup: () => void;
  onToggleEnabled: (enabled: boolean) => void;
  togglePending: boolean;
}

/**
 * Rail Manage controls: the enable switch and the overflow actions. Update is
 * the OS-head primary action, never duplicated here. A dev overlay shadows the
 * published row without owning it, so the switch is withheld while the
 * workspace overlay is selected. Trust reads as one plain word; the badges live under Advanced.
 */
export function MarketplaceDetailExtensionActions({
  extension,
  facts,
  onRequestProvenance,
  onRequestRemoval,
  onRequestSetup,
  onToggleEnabled,
  togglePending,
}: MarketplaceDetailExtensionActionsProps) {
  const locale = useLocale();

  const trustWord = extensionTrustWord(facts, locale);
  return (
    <div className="flex flex-col gap-2 px-3.5 pb-1.5">
      <div className="flex items-center gap-1.5" data-testid="extension-enabled-toggle">
        <PropertyRow
          className="min-w-0 flex-1"
          editor={
            <EnabledSwitch
              checked={extension.enabled}
              dev={facts.dev}
              disabled={togglePending}
              onCheckedChange={onToggleEnabled}
            />
          }
          label={
            <span id="marketplace-extension-enabled-label">
              {m.marketplace_enabled({}, { locale })}
            </span>
          }
        />
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button
                aria-label={m.marketplace_actions_for_name({ name: extension.name }, { locale })}
                size="icon-sm"
                variant="quiet"
              />
            }
          >
            <MoreHorizontal aria-hidden="true" />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {!facts.dev ? (
              <>
                {extension.inputs.length > 0 ? (
                  <DropdownMenuItem onClick={onRequestSetup}>
                    {m.marketplace_setup_2({}, { locale })}
                  </DropdownMenuItem>
                ) : null}
                <DropdownMenuItem onClick={onRequestProvenance}>
                  {m.marketplace_provenance({}, { locale })}
                </DropdownMenuItem>
                <DropdownMenuSeparator />
              </>
            ) : null}
            <DropdownMenuItem className="text-destructive" onClick={onRequestRemoval}>
              {facts.dev
                ? m.marketplace_unlink_local_copy({}, { locale })
                : m.marketplace_remove({}, { locale })}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      {trustWord ? (
        <p className="text-form-label text-subtle" data-testid="extension-trust-word">
          {trustWord}
        </p>
      ) : null}
      {facts.dev ? (
        <p
          className="text-form-label text-muted-foreground"
          data-testid="extension-dev-overlay-note"
        >
          {m.marketplace_this_project_runs_a_local_development_copy_turning({}, { locale })}
        </p>
      ) : null}
    </div>
  );
}

function EnabledSwitch({
  checked,
  dev,
  disabled,
  onCheckedChange,
}: {
  checked: boolean;
  dev: boolean;
  disabled: boolean;
  onCheckedChange: (enabled: boolean) => void;
}) {
  const locale = useLocale();

  const control = (
    <Switch
      aria-labelledby="marketplace-extension-enabled-label"
      checked={checked}
      data-testid="extension-enabled-switch"
      disabled={disabled || dev}
      onCheckedChange={onCheckedChange}
    />
  );
  if (!dev) return control;
  return (
    <Tooltip>
      <TooltipTrigger render={<span className="inline-flex" />}>{control}</TooltipTrigger>
      <TooltipContent>
        {m.marketplace_turning_it_on_or_off_applies_to_the({}, { locale })}
      </TooltipContent>
    </Tooltip>
  );
}

function extensionTrustWord(facts: ExtensionTrustFacts, locale = getLocale()): string | null {
  if (facts.dev) return m.marketplace_local_development_copy({}, { locale });
  if (facts.checksumVerified) return m.marketplace_verified_by_compozyos({}, { locale });
  if (facts.digestMatched) return m.marketplace_integrity_checked({}, { locale });
  return null;
}
