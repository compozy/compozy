import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, Repeat2 } from "@compozy/ui/icons";

import { Empty } from "@compozy/ui";

import { useLoopConfigureLocation } from "./hooks/use-loop-configure-location";
import { LoopUnboundState } from "./loop-unbound-state";
import { LoopConfigureDialog } from "@/systems/loops";

/**
 * The no-fork Configure surface (design §4.7): a dialog over a dimmed backdrop that
 * writes the per-loop `loop_config` store. Opened from the detail Configure action (task 19);
 * closing or saving returns to the loop detail. Structural edits route to the fork editor.
 */
export function LoopConfigureLocation({ name }: { name: string }) {
  const locale = useLocale();
  const { close, configQuery, loopQuery, openEditor, scope, workspaceId } =
    useLoopConfigureLocation(name);

  if (workspaceId === "") {
    return (
      <LoopUnboundState
        description={m.shell_apps_open_this_loop_from_the_loops_catalog({}, { locale })}
        scope={scope}
        testId="loop-configure-no-workspace"
      />
    );
  }
  // The dialog opens at once with its chrome over placeholders, and the form takes its place in
  // the same dialog when the reads answer. Pending covers a window whose reads have not started.
  if (loopQuery.isPending || configQuery.isPending) {
    return (
      <LoopConfigureDialog
        key={name}
        name={name}
        onOpenChange={next => {
          if (!next) close();
        }}
        open
        workspaceId={workspaceId}
      />
    );
  }
  // Gate on the config load failing too: `getLoopConfig` returns null only on 404 (an
  // expected "unconfigured" loop); a hard load error (500/network) must NOT open the sheet
  // on defaults, or a Save would silently overwrite the real stored config (R-003). Gate on
  // `isLoadingError` (first-fetch failure with no cached data), so a transient background
  // refetch failure keeps the sheet mounted over stale-but-valid config instead of tearing
  // it down and discarding the operator's in-progress edits (R-001, round 2).
  if (loopQuery.isLoadingError || !loopQuery.data || configQuery.isLoadingError) {
    const message =
      loopQuery.error?.message ??
      configQuery.error?.message ??
      m.shell_apps_loop_not_found({ name }, { locale });
    return (
      <ConfigureState
        description={message}
        icon={AlertCircle}
        testId="loop-configure-error"
        title={m.shell_apps_couldnt_open_this_loop({}, { locale })}
      />
    );
  }

  if (!configQuery.effectiveConfig) {
    return (
      <ConfigureState
        description={m.shell_apps_couldnt_load_this_loops_settings_try_again_in({}, { locale })}
        icon={AlertCircle}
        testId="loop-configure-effective-error"
        title={m.shell_apps_couldnt_load_settings({}, { locale })}
      />
    );
  }

  return (
    <LoopConfigureDialog
      key={name}
      open
      workspaceId={workspaceId}
      loop={loopQuery.data}
      config={configQuery.data ?? null}
      effectiveConfig={configQuery.effectiveConfig}
      onOpenChange={next => {
        if (!next) close();
      }}
      onOpenEditor={openEditor}
    />
  );
}

interface ConfigureStateProps {
  title: string;
  description: string;
  testId: string;
  icon?: typeof Repeat2;
}

function ConfigureState({ title, description, testId, icon = Repeat2 }: ConfigureStateProps) {
  return (
    <div
      className="flex min-h-0 flex-1 items-center justify-center px-6 py-10"
      data-testid={testId}
    >
      <Empty className="max-w-md" description={description} icon={icon} title={title} />
    </div>
  );
}
