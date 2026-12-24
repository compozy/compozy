import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle } from "@compozy/ui/icons";

import { AgentAvatar, Empty, PillGroup, SearchInput, useTopbarSlot } from "@compozy/ui";

import { agentAvatarAppearance, humanizeAgentSlug } from "@/systems/agent";
import { ActivitySwitch } from "@/systems/cases";
import { PROFILE_SPRITE_URL } from "@/systems/profiles";

import { useActivityPage } from "../../hooks/use-activity-page";
import type { ActivityFilter } from "../../lib/activity-view";
import { ActivityPageView } from "./activity-page-view";
import { HomeDashboardSkeleton } from "../home-dashboard-skeleton";

const FILTERS = (locale: Locale): { value: ActivityFilter; label: string }[] => [
  {
    value: "all",
    get label() {
      return m.dashboard_everything({}, { locale });
    },
  },
  {
    value: "unattended",
    get label() {
      return m.dashboard_nobody_watching({}, { locale });
    },
  },
];

function agentMark(name: string, size: number) {
  const label = humanizeAgentSlug(name);
  return {
    label,
    avatar: (
      <AgentAvatar
        appearance={agentAvatarAppearance(undefined, name)}
        label={label}
        quietIdle
        size={size}
        spriteUrl={PROFILE_SPRITE_URL}
        surfaceClassName="ring-card"
      />
    ),
  };
}

export function ActivityPage({ onBack }: { onBack: () => void }) {
  const locale = useLocale();

  const page = useActivityPage();

  useTopbarSlot({
    crumb: m.dashboard_activity({}, { locale }),
    crumbs: [{ id: "dashboard", label: m.dashboard_dashboard({}, { locale }), onSelect: onBack }],
    onBack,
    toolbar: (
      <>
        <ActivitySwitch view="actions" />
        <PillGroup
          items={FILTERS(locale)}
          onChange={page.setFilter}
          size="sm"
          value={page.filter}
        />
        <SearchInput
          aria-label={m.dashboard_search_activity({}, { locale })}
          containerClassName="ms-auto w-64 max-w-full"
          onChange={page.setQuery}
          placeholder={m.dashboard_search_activity_9({}, { locale })}
          value={page.query}
        />
      </>
    ),
  });

  if (page.error) {
    return (
      <Empty
        cause={page.error.message}
        className="min-h-full"
        icon={AlertCircle}
        role="alert"
        size="compact"
        title={m.dashboard_couldnt_load_activity({}, { locale })}
      />
    );
  }
  if (!page.model) return <HomeDashboardSkeleton usageWindow={7} />;
  return (
    <ActivityPageView
      agentMark={agentMark}
      filter={page.filter}
      model={page.model}
      rows={page.rows}
      truncated={page.truncated}
      workspaceName={null}
    />
  );
}
