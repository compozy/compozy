import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";

import { isProviderEnabled } from "@/systems/providers";
import type { StatusPayload } from "@/systems/status";

export interface HomeSystemTile {
  key: string;
  label: string;
  value: string;
  detail?: string;
  tone?: "success" | "warning" | "destructive";
}

export interface HomeSystemModel {
  allNormal: boolean;
  summary: string;
  tiles: HomeSystemTile[];
}

export interface HomeSystemActivity {
  hookRunsToday: number | undefined;
  hookFailuresToday: number | undefined;
  retentionDays: number | undefined;
}

/** A tile plus whether it flags the system as not-normal and its summary phrase. */
interface HomeSystemSection {
  tile: HomeSystemTile;
  warning?: boolean;
  summary?: string;
}

/** The daemon sends `none` for a provider that needs no sign-in. */
const READY_PROVIDER_STATES = new Set(["authenticated", "none"]);

function formatUptime(uptimeSeconds: number, locale: Locale = getLocale()): string {
  const days = Math.floor(uptimeSeconds / 86_400);
  const hours = Math.floor((uptimeSeconds % 86_400) / 3600);
  if (days > 0) {
    return m.dashboard_days_d_hours_h({ days, hours }, { locale });
  }
  const minutes = Math.floor((uptimeSeconds % 3600) / 60);
  if (hours > 0) {
    return m.dashboard_hours_h_minutes_m({ hours, minutes }, { locale });
  }
  return m.dashboard_minutes_m({ minutes }, { locale });
}

function daemonSection(status: StatusPayload, locale: Locale = getLocale()): HomeSystemSection {
  const running = m.dashboard_running_for_format_uptime(
    {
      format_uptime: String(formatUptime(status.health.uptime_seconds, locale)),
    },
    { locale }
  );
  return {
    tile: {
      key: "daemon",
      label: "CompozyOS",
      value: m.dashboard_running({}, { locale }),
      detail: running,
      tone: "success",
    },
    summary: running,
  };
}

function providersSection(
  status: StatusPayload,
  locale: Locale = getLocale()
): HomeSystemSection | null {
  const enabled = (status.providers ?? []).filter(isProviderEnabled);
  const ready = enabled.filter(provider => READY_PROVIDER_STATES.has(provider.state));
  // Only a failed check of a provider in use is a problem: a provider that nobody set up, or whose
  // sign-in was not checked, says nothing about this installation.
  const failed = enabled.filter(
    provider =>
      provider.in_use && !provider.unverified && !READY_PROVIDER_STATES.has(provider.state)
  );
  const providers = [...failed, ...ready];
  if (providers.length === 0) return null;
  const healthy = ready.length;
  const names = providers
    .map(provider => provider.display_name ?? provider.name)
    .slice(0, 3)
    .join(" · ");
  const allHealthy = failed.length === 0;
  return {
    tile: {
      key: "providers",
      label: m.dashboard_providers({}, { locale }),
      value: m.dashboard_healthy_of_length_ready({ healthy, length: providers.length }, { locale }),
      detail: names,
      tone: allHealthy ? "success" : "warning",
    },
    warning: !allHealthy,
    summary: m.dashboard_healthy_of_length_providers_ready(
      { healthy, length: providers.length },
      { locale }
    ),
  };
}

function formatNextFire(nextFire: string, locale: Locale = getLocale()): string {
  const time = new Date(nextFire).toLocaleTimeString(locale, {
    hour: "2-digit",
    hourCycle: "h23",
    minute: "2-digit",
  });
  return m.dashboard_next_run_time({ time }, { locale });
}

function automationSection(status: StatusPayload, locale: Locale = getLocale()): HomeSystemSection {
  const { enabled, next_fire: nextFire } = status.automation;
  return {
    tile: {
      key: "automations",
      label: m.dashboard_automations({}, { locale }),
      value: enabled ? m.dashboard_on({}, { locale }) : m.dashboard_off({}, { locale }),
      detail: nextFire ? formatNextFire(nextFire, locale) : undefined,
      tone: enabled ? "success" : undefined,
    },
  };
}

function loopExecutionsSection(
  status: StatusPayload,
  locale: Locale = getLocale()
): HomeSystemSection | null {
  const pause = status.scheduler_pause;
  if (pause?.paused) {
    const reason = pause.reason?.trim();
    return {
      tile: {
        key: "loop_executions",
        label: m.dashboard_loop_runner({}, { locale }),
        value: m.dashboard_paused({}, { locale }),
        detail: reason || m.dashboard_new_loop_steps_stay_queued_until_resumed({}, { locale }),
        tone: "warning",
      },
      warning: true,
      summary: m.dashboard_loop_runner_paused({}, { locale }),
    };
  }

  const execs = status.loop_executions;
  if (!execs) return null;
  const stuckCount = execs.stuck_executions?.length ?? 0;
  const orphanCount = execs.active_orphan_executions ?? 0;
  const statusDegraded = execs.status !== "" && execs.status !== "ok";
  if (statusDegraded || stuckCount > 0 || orphanCount > 0) {
    const detail =
      stuckCount > 0
        ? stuckCount === 1
          ? m.dashboard_one_stuck({}, { locale })
          : m.dashboard_many_stuck({ count: stuckCount }, { locale })
        : orphanCount > 0
          ? orphanCount === 1
            ? m.dashboard_one_orphan({}, { locale })
            : m.dashboard_many_orphan({ count: orphanCount }, { locale })
          : m.dashboard_active_executions_active_queue_depth_total_queued(
              {
                active_executions: execs.active_executions,
                queue_depth_total: execs.queue_depth_total,
              },
              { locale }
            );
    return {
      tile: {
        key: "loop_executions",
        label: m.dashboard_loop_runner({}, { locale }),
        value: m.dashboard_needs_a_look({}, { locale }),
        detail,
        tone: "warning",
      },
      warning: true,
      summary:
        stuckCount > 0
          ? stuckCount === 1
            ? m.dashboard_one_stuck_loop({}, { locale })
            : m.dashboard_many_stuck_loop({ count: stuckCount }, { locale })
          : m.dashboard_loop_runner_needs_a_look({}, { locale }),
    };
  }

  const parts: string[] = [];
  if (execs.active_executions > 0) {
    parts.push(
      m.dashboard_active_executions_active(
        { active_executions: execs.active_executions },
        { locale }
      )
    );
  }
  if (execs.queue_depth_total > 0) {
    parts.push(
      m.dashboard_queue_depth_total_queued(
        { queue_depth_total: execs.queue_depth_total },
        { locale }
      )
    );
  }
  return {
    tile: {
      key: "loop_executions",
      label: m.dashboard_loop_runner({}, { locale }),
      value: m.dashboard_ready({}, { locale }),
      detail: parts.length > 0 ? parts.join(" · ") : m.dashboard_idle({}, { locale }),
      tone: "success",
    },
  };
}

function hooksSection(
  hookRunsToday: number,
  hookFailuresToday = 0,
  locale: Locale = getLocale()
): HomeSystemSection {
  const failed = hookFailuresToday > 0;
  return {
    tile: {
      key: "hooks",
      label: "Hooks",
      value: m.dashboard_hook_runs_today_runs_today({ hook_runs_today: hookRunsToday }, { locale }),
      detail: failed
        ? m.dashboard_hook_failures_today_failed(
            { hook_failures_today: hookFailuresToday },
            { locale }
          )
        : m.dashboard_none_failed({}, { locale }),
      tone: failed ? "warning" : "success",
    },
    warning: failed,
  };
}

function retentionSection(retentionDays: number, locale: Locale = getLocale()): HomeSystemSection {
  return {
    tile: {
      key: "retention",
      label: m.dashboard_data_kept({}, { locale }),
      value:
        retentionDays === 0
          ? m.dashboard_forever({}, { locale })
          : m.dashboard_retention_days_days({ retention_days: retentionDays }, { locale }),
      detail: m.dashboard_activity_usage_and_approvals({}, { locale }),
    },
  };
}

function statusSections(
  status: StatusPayload | undefined,
  locale: Locale = getLocale()
): (HomeSystemSection | null)[] {
  if (!status) return [];
  return [
    daemonSection(status, locale),
    providersSection(status, locale),
    loopExecutionsSection(status, locale),
    automationSection(status, locale),
  ];
}

/** Projects daemon status and today's hook/retention facts into the Home system panel model. */
export function buildHomeSystemModel(
  status: StatusPayload | undefined,
  activity: HomeSystemActivity,
  locale: Locale = getLocale()
): HomeSystemModel {
  const { hookRunsToday, hookFailuresToday, retentionDays } = activity;
  const sections = [
    ...statusSections(status, locale),
    hookRunsToday === undefined ? null : hooksSection(hookRunsToday, hookFailuresToday, locale),
    retentionDays === undefined ? null : retentionSection(retentionDays, locale),
  ].filter((section): section is HomeSystemSection => section !== null);

  const warning = sections.some(section => section.warning === true);
  return {
    allNormal: !warning && status !== undefined,
    summary: sections.flatMap(section => (section.summary ? [section.summary] : [])).join(" · "),
    tiles: sections.map(section => section.tile),
  };
}
