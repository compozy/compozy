import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { Eye, Pause, Play, RefreshCw, Settings, X } from "@compozy/ui/icons";
import { Button, Pill } from "@compozy/ui";

import {
  AgentMark,
  agentAvatarAppearance,
  agentInstanceResumeBlocked,
  agentScopeLabel,
  type AgentInstancePayload,
} from "@/systems/agent/companion-view";
import type { companionStateBadge } from "./always-on-companion-types";

export function CompanionPanelHeader({
  instance,
  badge,
  readOnly,
  previewRunning,
  canOpenSettings,
  onClose,
  onTogglePause,
  onCheckNow,
  onPreviewRead,
  onOpenSettings,
}: {
  instance: AgentInstancePayload;
  badge: ReturnType<typeof companionStateBadge>;
  readOnly: boolean;
  previewRunning: boolean;
  canOpenSettings: boolean;
  onClose: () => void;
  onTogglePause: () => void;
  onCheckNow: () => void;
  onPreviewRead: () => void;
  onOpenSettings?: () => void;
}) {
  const locale = useLocale();

  const paused = instance.state === "paused";
  const resumeBlocked = agentInstanceResumeBlocked(instance);
  const appearance = agentAvatarAppearance(instance.resolved_appearance, instance.agent_name);
  return (
    <header className="flex shrink-0 flex-col gap-3 border-b border-line px-4 py-3.5">
      <div className="flex items-center gap-2.5">
        <AgentMark
          appearance={appearance}
          label={instance.label}
          provider={instance.provider}
          quietIdle
          size={28}
          state={badge.avatarState}
        />
        <div className="flex min-w-0 flex-1 flex-col">
          <div className="flex items-center gap-1.5">
            <h2 className="truncate text-item-title font-medium text-fg-strong">
              {instance.label}
            </h2>
            <Pill size="xs" tone="neutral">
              {agentScopeLabel(instance.scope, locale)}
            </Pill>
          </div>
          {instance.provider ? (
            <span className="truncate text-eyebrow text-subtle">{instance.provider}</span>
          ) : null}
        </div>
        <Pill size="xs" tone={badge.tone}>
          {badge.label}
        </Pill>
        <Button
          aria-label={m.session_background_close_companion_panel({}, { locale })}
          onClick={onClose}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" />
        </Button>
      </div>

      <div className="flex flex-wrap items-center gap-1.5">
        {!readOnly ? (
          <>
            <Button
              disabled={paused && resumeBlocked}
              onClick={onTogglePause}
              size="xs"
              type="button"
              variant="secondary"
            >
              {paused ? (
                <Play aria-hidden="true" className="size-3" />
              ) : (
                <Pause aria-hidden="true" className="size-3" />
              )}
              {paused
                ? m.session_background_resume({}, { locale })
                : m.session_background_pause({}, { locale })}
            </Button>
            <Button
              disabled={paused}
              onClick={onCheckNow}
              size="xs"
              type="button"
              variant="secondary"
            >
              <RefreshCw aria-hidden="true" className="size-3" />
              {m.session_background_check_now({}, { locale })}
            </Button>
            <Button
              disabled={previewRunning}
              onClick={onPreviewRead}
              size="xs"
              type="button"
              variant="secondary"
            >
              <Eye aria-hidden="true" className="size-3" />
              {m.session_background_preview_read({}, { locale })}
            </Button>
          </>
        ) : null}
        {canOpenSettings && onOpenSettings ? (
          <Button
            className="ml-auto"
            onClick={onOpenSettings}
            size="xs"
            type="button"
            variant="quiet"
          >
            <Settings aria-hidden="true" className="size-3" />
            {m.session_background_open_settings({}, { locale })}
          </Button>
        ) : null}
      </div>
    </header>
  );
}
