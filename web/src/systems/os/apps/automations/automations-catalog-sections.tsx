import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  ListingToolbar,
  PAGE_CONTENT_GUTTER,
  buttonVariants,
} from "@compozy/ui";

import type { useAutomationsPage } from "../automation/use-automation-page";
import {
  AutomationListFilters,
  AutomationStartViews,
  AutomationSuggestionsPanel,
} from "@/systems/automation";
import { WorkspaceBadge } from "@/systems/workspace";
import { AutomationPartialAlert } from "./automations-catalog-parts";

type AutomationsPage = ReturnType<typeof useAutomationsPage>;

/** Start views, search, filters and the cards/rows toggle of the automations listing. */
export function AutomationsCatalogToolbar({ page }: { page: AutomationsPage }) {
  const locale = useLocale();
  return (
    <ListingToolbar>
      <ListingToolbar.Leading>
        <AutomationStartViews counts={page.counts} onChange={page.setStart} value={page.start} />
        <ListingToolbar.Search
          aria-label={m.shell_apps_search_automations({}, { locale })}
          data-testid="automation-search-input"
          onChange={page.setSearchQuery}
          placeholder={m.shell_apps_search_automations({}, { locale })}
          value={page.searchQuery}
        />
        <ListingToolbar.Filters>
          <AutomationListFilters
            handlers={{
              onEnabledChange: page.setEnabledFilter,
              onLoopChange: page.setLoopFilter,
              onProjectsChange: page.setProjectFilter,
              onSourceChange: page.setSourceFilter,
              onTargetChange: page.setTargetFilter,
            }}
            projectField={page.projectFilterField}
            state={{
              enabled: page.enabledFilter,
              loop: page.loopFilter,
              projects: page.projectFilter,
              source: page.sourceFilter,
              target: page.targetFilter,
            }}
          />
        </ListingToolbar.Filters>
      </ListingToolbar.Leading>
      <ListingToolbar.Trailing>
        <ListingToolbar.ViewToggle onChange={page.setView} value={page.view} />
      </ListingToolbar.Trailing>
    </ListingToolbar>
  );
}

/** Runtime unavailability, a partial kind failure, or a failed refresh over loaded rows. */
export function AutomationsCatalogBanner({ page }: { page: AutomationsPage }) {
  const locale = useLocale();
  if (page.unavailableMessage) {
    return (
      <div className="border-b border-line py-3">
        <div className={PAGE_CONTENT_GUTTER}>
          <Alert data-testid="automations-runtime-alert" variant="warning">
            <AlertCircle aria-hidden="true" className="size-4" />
            <AlertTitle>
              {m.shell_apps_automations_arent_available_right_now({}, { locale })}
            </AlertTitle>
            <AlertDescription>
              {page.unavailableMessage}
              <div className="mt-2">
                <Link
                  className={buttonVariants({ size: "sm", variant: "secondary" })}
                  to="/settings/automation"
                >
                  {m.shell_apps_open_settings({}, { locale })}
                </Link>
              </div>
            </AlertDescription>
          </Alert>
        </div>
      </div>
    );
  }
  if (page.partialFailure) {
    return <AutomationPartialAlert failed={page.partialFailure} onRetry={page.retry} />;
  }
  if (page.loadError && page.items.length > 0) {
    return <AutomationPartialAlert failed="refresh" onRetry={page.retry} />;
  }
  return null;
}

/** First-run starters: a schedule or an event. */
export function AutomationsFirstRunActions() {
  const locale = useLocale();
  return (
    <div className="flex flex-wrap justify-center gap-2">
      <Link
        className={buttonVariants({ size: "sm", variant: "neutral" })}
        data-testid="automations-empty-start-schedule"
        search={{ create: 1, start: "schedule" }}
        to="/automations"
      >
        {m.shell_apps_on_a_schedule({}, { locale })}
      </Link>
      <Link
        className={buttonVariants({ size: "sm", variant: "neutral" })}
        data-testid="automations-empty-start-event"
        search={{ create: 1, start: "event" }}
        to="/automations"
      >
        {m.shell_apps_when_something_happens({}, { locale })}
      </Link>
    </div>
  );
}

/** Suggestions shown in the unfiltered listing, badged by project under All projects. */
export function AutomationsCatalogSuggestions({ page }: { page: AutomationsPage }) {
  const source = page.suggestionsSource;
  if (!source) return null;
  const suggestionProject = page.suggestionProject;
  return (
    <AutomationSuggestionsPanel
      key={source.kind === "all" ? "all" : source.workspaceID}
      projectBadge={
        suggestionProject
          ? suggestion => <WorkspaceBadge identity={suggestionProject(suggestion)} />
          : undefined
      }
      onReview={page.openSuggestion}
      routinesOnly={!page.firstRun}
      source={source}
      timeZone={page.timeZone}
    />
  );
}
