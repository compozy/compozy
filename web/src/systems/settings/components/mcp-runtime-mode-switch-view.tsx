import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";

import { cn, Switch } from "@compozy/ui";

export interface MCPRuntimeModeSwitchViewProps {
  /** Runtime display name ("Claude Code"). */
  runtimeName: string;
  checked: boolean;
  pending?: boolean;
  error?: string | null;
  onCheckedChange: (checked: boolean) => void;
  /** Visible caption beside the switch; the accessible name always names the runtime. */
  label?: string;
  className?: string;
  "data-testid"?: string;
}

/** "Use in CompozyOS sessions": whether CompozyOS sessions also load the runtime's own servers. */
export function MCPRuntimeModeSwitchView({
  runtimeName,
  checked,
  pending = false,
  error,
  onCheckedChange,
  label: providedLabel,
  className,
  "data-testid": testId,
}: MCPRuntimeModeSwitchViewProps) {
  const locale = useLocale();
  const label =
    providedLabel === undefined
      ? m.settings_mcp_use_in_compozyos_sessions({}, { locale })
      : providedLabel;

  const errorId = useId();
  return (
    <span
      className={cn(
        "ms-auto flex min-w-0 max-w-full flex-col items-end gap-1 wrap-anywhere",
        className
      )}
    >
      <label className="flex items-center gap-2 text-small-body text-muted-foreground">
        {label}
        <Switch
          aria-busy={pending || undefined}
          aria-describedby={error ? errorId : undefined}
          aria-label={m.settings_mcp_use_runtime_name_s_own_mcp_servers_in(
            { runtime_name: runtimeName },
            { locale }
          )}
          checked={checked}
          data-testid={testId}
          disabled={pending}
          onCheckedChange={onCheckedChange}
        />
      </label>
      {error ? (
        <span className="text-form-hint text-destructive" id={errorId} role="alert">
          {error}
        </span>
      ) : null}
    </span>
  );
}
