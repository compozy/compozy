import type { ReactNode } from "react";
import { cn } from "@compozy/ui";

export interface OsWorkspacesCaptionModel {
  /** Crossfade key — changes on every focus move. */
  key: string;
  title: string;
  /** One optional plain-language clause (add tile / Global identity only). */
  meta?: string;
  /** `root_dir` for workspaces; picker hint for the add tile; `~` for Global. */
  path?: string;
}

export interface OsWorkspacesCaptionProps {
  model: OsWorkspacesCaptionModel;
  reducedMotion: boolean;
  actions?: ReactNode;
}

/**
 * Identity of the focused tile, written once under the strip: name + path.
 * No agent/session counts live here (locked caption contract). The reserved
 * min-height keeps the strip still while captions change length.
 */
export function OsWorkspacesCaption({ model, reducedMotion, actions }: OsWorkspacesCaptionProps) {
  return (
    <div
      data-slot="os-workspaces-caption"
      data-testid="os-workspaces-caption"
      className="mt-4 flex min-h-workspaces-caption w-full min-w-0 flex-col items-center text-center shell-wide:min-h-workspaces-caption-wide"
    >
      <div
        key={model.key}
        className={cn(
          "flex max-w-full min-w-0 flex-col items-center gap-workspaces-caption-gap wrap-anywhere",
          !reducedMotion && "os-wsov-cap-swap"
        )}
      >
        <div className="relative inline-flex max-w-[calc(100%-5rem)] items-center">
          <b className="min-w-0 text-item-title font-medium tracking-tight text-fg-strong">
            {model.title}
          </b>
          {actions ? <div className="absolute start-full ms-1">{actions}</div> : null}
        </div>
        {model.meta ? (
          <span className="text-form-label text-muted-foreground">{model.meta}</span>
        ) : null}
        {model.path ? (
          <span className="font-mono text-mono-id text-muted-foreground tabular-nums">
            {model.path}
          </span>
        ) : null}
      </div>
    </div>
  );
}
