import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import {
  buttonVariants,
  cn,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  Disclosure,
  Logo,
  MetadataList,
  MetadataListRow,
  Skeleton,
  SkeletonRegion,
  SkeletonText,
  Time,
} from "@compozy/ui";

import { useDaemonStatus, useStatus } from "@/systems/status";

export interface OsAboutDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

const UNKNOWN = "—";

/** The headline rows' labels: static copy, so the loading shape names them too. */
function aboutLabels(locale: Locale) {
  return {
    version: m.shell_version({}, { locale }),
    status: m.shell_status({}, { locale }),
    started: m.shell_started({}, { locale }),
  };
}
const ABOUT_VALUE_PROPS = { className: "truncate font-mono text-micro text-fg" };

/**
 * Installation identity, straight from `/api/status`. Only fields the daemon
 * actually puts on the wire are shown — build SHA, Go version, and OS/arch live
 * in `internal/version` but are never published, so they are not invented here.
 */
export function OsAboutDialog({ open, onOpenChange }: OsAboutDialogProps) {
  const locale = useLocale();
  const labels = aboutLabels(locale);
  const daemon = useDaemonStatus({ enabled: open });
  const status = useStatus({ enabled: open });
  const rows = daemon.data
    ? [
        { id: "version", label: labels.version, value: daemon.data.version ?? UNKNOWN },
        {
          id: "status",
          label: labels.status,
          value:
            daemon.data.status === "running"
              ? m.shell_running_2({}, { locale })
              : daemon.data.status,
        },
        {
          id: "started",
          label: labels.started,
          value: <Time iso={daemon.data.started_at} />,
        },
      ]
    : [];
  // Operator detail stays one step deeper: closed by default (calm defaults).
  const technicalRows = daemon.data
    ? [
        { id: "pid", label: m.shell_process({}, { locale }), value: String(daemon.data.pid) },
        {
          id: "http",
          label: m.shell_http({}, { locale }),
          value: `${daemon.data.http_host}:${daemon.data.http_port}`,
        },
        { id: "socket", label: m.shell_socket({}, { locale }), value: daemon.data.socket },
        {
          id: "home",
          label: m.shell_home_directory({}, { locale }),
          value: daemon.data.user_home_dir,
        },
        {
          id: "config",
          label: m.shell_config_file({}, { locale }),
          value: status.data?.config.config_file ?? UNKNOWN,
        },
      ]
    : [];

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        unframed
        data-testid="os-about-dialog"
        className="flex max-h-[min(var(--height-modal-md),80vh)] w-full flex-col sm:max-w-(--width-modal-sm)"
      >
        <DialogHeader variant="ruled" className="flex-row items-center gap-3 pe-14">
          <Logo variant="symbol" decorative className="size-6" />
          <div className="flex min-w-0 flex-col gap-1">
            <DialogTitle>CompozyOS</DialogTitle>
            <DialogDescription>
              {m.shell_an_operating_system_for_ai_agents({}, { locale })}
            </DialogDescription>
          </div>
        </DialogHeader>
        <div className="min-h-0 min-w-0 flex-1 overflow-y-auto overscroll-contain px-5 py-4 wrap-anywhere">
          {daemon.isPending ? <AboutRowsSkeleton /> : null}
          {daemon.isError ? (
            <p className="text-small-body text-destructive" role="status">
              {m.shell_compozy_os_status_is_unavailable_the_desktop_keeps({}, { locale })}
            </p>
          ) : null}
          {rows.length > 0 ? (
            <div className="flex flex-col gap-4">
              <AboutRows rows={rows} />
              <Disclosure label={m.shell_technical_details({}, { locale })} size="md">
                <AboutRows rows={technicalRows} />
              </Disclosure>
            </div>
          ) : null}
          <a
            href="/THIRD_PARTY_NOTICES.md"
            download="THIRD_PARTY_NOTICES.md"
            className={cn(buttonVariants({ size: "sm", variant: "link" }), "mt-2 px-0")}
          >
            {m.shell_download_licenses({}, { locale })}
          </a>
        </div>
      </DialogContent>
    </Dialog>
  );
}

function AboutRows({
  rows,
}: {
  rows: readonly { id: string; label: string; value: React.ReactNode }[];
}) {
  return (
    <MetadataList>
      {rows.map(row => (
        <MetadataListRow
          key={row.id}
          data-testid={`os-about-row-${row.id}`}
          label={row.label}
          valueProps={
            row.id === "status" || row.id === "started"
              ? { className: "text-small-body text-fg" }
              : ABOUT_VALUE_PROPS
          }
        >
          {row.value}
        </MetadataListRow>
      ))}
    </MetadataList>
  );
}

/**
 * The identity rows while the daemon status is read: the real labels over blocks for the values,
 * and the closed Technical details fold as a chevron and a line, under one busy region.
 */
function AboutRowsSkeleton() {
  const locale = useLocale();
  return (
    <SkeletonRegion
      className="flex flex-col gap-4"
      label={m.shell_reading_compozy_os_status({}, { locale })}
    >
      <MetadataList aria-hidden="true">
        {Object.values(aboutLabels(locale)).map(label => (
          <MetadataListRow key={label} label={label} valueProps={ABOUT_VALUE_PROPS}>
            <SkeletonText className="w-32" />
          </MetadataListRow>
        ))}
      </MetadataList>
      <div aria-hidden="true" className="flex w-fit items-center gap-2 py-1 text-small-body">
        <Skeleton className="size-3.5 shrink-0 rounded-xs" />
        <SkeletonText className="w-28" />
      </div>
    </SkeletonRegion>
  );
}
