import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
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

const HEALTHY_PROVIDER_STATES = new Set(["ok", "ready", "authenticated"]);

function formatUptime(uptimeSeconds: number): string {
  const days = Math.floor(uptimeSeconds / 86_400);
  const hours = Math.floor((uptimeSeconds % 86_400) / 3600);
  if (days > 0) {
    return m.dashboard_days_d_hours_h({ days, hours });
  }
  const minutes = Math.floor((uptimeSeconds % 3600) / 60);
  if (hours > 0) {
    return m.dashboard_hours_h_minutes_m({ hours, minutes });
  }
  return m.dashboard_minutes_m({ minutes });
}

function daemonSection(status: StatusPayload): HomeSystemSection {
  const running = m.dashboard_running_for_format_uptime({
    format_uptime: String(formatUptime(status.health.uptime_seconds)),
  });
  return {
    tile: {
      key: "daemon",
      label: "CompozyOS",
      value: m.dashboard_running(),
      detail: running,
      tone: "success",
    },
    summary: running,
  };
}

function providersSection(status: StatusPayload): HomeSystemSection | null {
  const providers = status.providers ?? [];
  if (providers.length === 0) return null;
  const healthy = providers.filter(provider => HEALTHY_PROVIDER_STATES.has(provider.state)).length;
  const names = providers
    .map(provider => provider.display_name ?? provider.name)
    .slice(0, 3)
    .join(" · ");
  const allHealthy = healthy === providers.length;
  return {
    tile: {
      key: "providers",
      label: m.dashboard_providers(),
      value: m.dashboard_healthy_of_length_ready({ healthy, length: providers.length }),
      detail: names,
      tone: allHealthy ? "success" : "warning",
    },
    warning: !allHealthy,
    summary: m.dashboard_healthy_of_length_providers_ready({ healthy, length: providers.length }),
  };
}

function formatNextFire(nextFire: string): string {
  const time = new Date(nextFire).toLocaleTimeString(getLocale(), {
    hour: "2-digit",
    minute: "2-digit",
  });
  return m.dashboard_next_run_time({ time });
}

function automationSection(status: StatusPayload): HomeSystemSection {
  const { enabled, next_fire: nextFire } = status.automation;
  return {
    tile: {
      key: "automations",
      label: m.dashboard_automations(),
      value: enabled ? m.dashboard_on() : m.dashboard_off(),
      detail: nextFire ? formatNextFire(nextFire) : undefined,
      tone: enabled ? "success" : undefined,
    },
  };
}

function loopExecutionsSection(status: StatusPayload): HomeSystemSection | null {
  const pause = status.scheduler_pause;
  if (pause?.paused) {
    const reason = pause.reason?.trim();
    return {
      tile: {
        key: "loop_executions",
        label: m.dashboard_loop_runner(),
        value: m.dashboard_paused(),
        detail: reason || m.dashboard_new_loop_steps_stay_queued_until_resumed(),
        tone: "warning",
      },
      warning: true,
      summary: m.dashboard_loop_runner_paused(),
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
          ? m.dashboard_one_stuck()
          : m.dashboard_many_stuck({ count: stuckCount })
        : orphanCount > 0
          ? orphanCount === 1
            ? m.dashboard_one_orphan()
            : m.dashboard_many_orphan({ count: orphanCount })
          : m.dashboard_active_executions_active_queue_depth_total_queued({
              active_executions: execs.active_executions,
              queue_depth_total: execs.queue_depth_total,
            });
    return {
      tile: {
        key: "loop_executions",
        label: m.dashboard_loop_runner(),
        value: m.dashboard_needs_a_look(),
        detail,
        tone: "warning",
      },
      warning: true,
      summary:
        stuckCount > 0
          ? stuckCount === 1
            ? m.dashboard_one_stuck_loop()
            : m.dashboard_many_stuck_loop({ count: stuckCount })
          : m.dashboard_loop_runner_needs_a_look(),
    };
  }

  const parts: string[] = [];
  if (execs.active_executions > 0) {
    parts.push(
      m.dashboard_active_executions_active({ active_executions: execs.active_executions })
    );
  }
  if (execs.queue_depth_total > 0) {
    parts.push(
      m.dashboard_queue_depth_total_queued({ queue_depth_total: execs.queue_depth_total })
    );
  }
  return {
    tile: {
      key: "loop_executions",
      label: m.dashboard_loop_runner(),
      value: m.dashboard_ready(),
      detail: parts.length > 0 ? parts.join(" · ") : m.dashboard_idle(),
      tone: "success",
    },
  };
}

function hooksSection(hookRunsToday: number, hookFailuresToday = 0): HomeSystemSection {
  const failed = hookFailuresToday > 0;
  return {
    tile: {
      key: "hooks",
      label: "Hooks",
      value: m.dashboard_hook_runs_today_runs_today({ hook_runs_today: hookRunsToday }),
      detail: failed
        ? m.dashboard_hook_failures_today_failed({ hook_failures_today: hookFailuresToday })
        : m.dashboard_none_failed(),
      tone: failed ? "warning" : "success",
    },
    warning: failed,
  };
}

function retentionSection(retentionDays: number): HomeSystemSection {
  return {
    tile: {
      key: "retention",
      label: m.dashboard_data_kept(),
      value:
        retentionDays === 0
          ? m.dashboard_forever()
          : m.dashboard_retention_days_days({ retention_days: retentionDays }),
      detail: m.dashboard_activity_usage_and_approvals(),
    },
  };
}

function statusSections(status: StatusPayload | undefined): (HomeSystemSection | null)[] {
  if (!status) return [];
  return [
    daemonSection(status),
    providersSection(status),
    loopExecutionsSection(status),
    automationSection(status),
  ];
}

/** Projects daemon status and today's hook/retention facts into the Home system panel model. */
export function buildHomeSystemModel(
  status: StatusPayload | undefined,
  activity: HomeSystemActivity
): HomeSystemModel {
  const { hookRunsToday, hookFailuresToday, retentionDays } = activity;
  const sections = [
    ...statusSections(status),
    hookRunsToday === undefined ? null : hooksSection(hookRunsToday, hookFailuresToday),
    retentionDays === undefined ? null : retentionSection(retentionDays),
  ].filter((section): section is HomeSystemSection => section !== null);

  const warning = sections.some(section => section.warning === true);
  return {
    allNormal: !warning && status !== undefined,
    summary: sections.flatMap(section => (section.summary ? [section.summary] : [])).join(" · "),
    tiles: sections.map(section => section.tile),
  };
}
