import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
  ListingToolbar,
  Skeleton,
} from "@compozy/ui";

import type { ProviderStateLabel } from "../lib/provider-state";

const STATUS_LABEL = (locale: Locale): Record<ProviderStateLabel | "all", string> => ({
  get all() {
    return m.settings_providers_all({}, { locale });
  },
  get installed() {
    return m.settings_providers_ready({}, { locale });
  },
  get unconfigured() {
    return m.settings_providers_needs_setup({}, { locale });
  },
  get "binary-missing"() {
    return m.settings_providers_not_installed({}, { locale });
  },
  get "needs-sign-in"() {
    return m.settings_providers_needs_sign_in({}, { locale });
  },
  get "auth-unknown"() {
    return m.settings_providers_sign_in_unverified({}, { locale });
  },
  get "auth-unavailable"() {
    return m.settings_providers_sign_in_unavailable({}, { locale });
  },
  get disabled() {
    return m.settings_providers_disabled({}, { locale });
  },
});

export interface ProvidersToolbarProps {
  nameQuery: string;
  onNameQueryChange: (next: string) => void;
  statusFilter: ProviderStateLabel | null;
  onStatusChange: (next: ProviderStateLabel | null) => void;
}

export function ProvidersToolbar({
  nameQuery,
  onNameQueryChange,
  statusFilter,
  onStatusChange,
}: ProvidersToolbarProps) {
  const locale = useLocale();

  const statusValue = statusFilter ?? "all";

  return (
    <ListingToolbar data-testid="settings-providers-toolbar">
      <ListingToolbar.Leading>
        <ListingToolbar.Search
          aria-label={m.settings_providers_search_providers({}, { locale })}
          data-testid="settings-providers-search"
          onChange={onNameQueryChange}
          placeholder={m.settings_providers_search_providers({}, { locale })}
          value={nameQuery}
        />
        <ListingToolbar.Filters>
          <DropdownMenu>
            <DropdownMenuTrigger
              aria-label={m.settings_providers_filter_by_status({}, { locale })}
              data-testid="settings-providers-status-filter"
              render={<Button size="sm" type="button" variant="quiet" />}
            >
              <span className="text-subtle">{m.settings_providers_status({}, { locale })}</span>
              <span aria-hidden="true" className="text-faint">
                :
              </span>
              <span className="font-medium">{STATUS_LABEL(locale)[statusValue]}</span>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start">
              <DropdownMenuRadioGroup
                onValueChange={value =>
                  onStatusChange(value === "all" ? null : (value as ProviderStateLabel))
                }
                value={statusValue}
              >
                {(Object.keys(STATUS_LABEL(locale)) as Array<ProviderStateLabel | "all">).map(
                  value => (
                    <DropdownMenuRadioItem
                      data-testid={`settings-providers-status-${value}`}
                      key={value}
                      value={value}
                    >
                      {STATUS_LABEL(locale)[value]}
                    </DropdownMenuRadioItem>
                  )
                )}
              </DropdownMenuRadioGroup>
            </DropdownMenuContent>
          </DropdownMenu>
        </ListingToolbar.Filters>
      </ListingToolbar.Leading>
    </ListingToolbar>
  );
}

/** The toolbar in skeleton form: a search field and the status filter, as blocks of their size. */
export function ProvidersToolbarSkeleton() {
  return (
    <ListingToolbar aria-hidden="true">
      <ListingToolbar.Leading>
        <Skeleton className="h-search min-w-search-input-floor shrink basis-search-input rounded-pill" />
        <Skeleton className="h-button-sm w-28 rounded-pill" />
      </ListingToolbar.Leading>
    </ListingToolbar>
  );
}
