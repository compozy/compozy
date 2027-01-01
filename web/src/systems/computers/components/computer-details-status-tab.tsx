import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useState, type ReactNode } from "react";
import { Copy, RefreshCw, TriangleAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  CodeBlock,
  Disclosure,
  MonoId,
  Progress,
  ProgressLabel,
  ProgressValue,
  PropertyRow,
  Spinner,
  toast,
  writeClipboard,
} from "@compozy/ui";

import type { ComputerFixture } from "../lib/remote-computers-types";
import { buildConnectionCheckSteps } from "../lib/computer-setup-steps";
import { ComputerLoadMeter } from "./computer-load-meter";
import { StepProgressList, type StepProgressItem } from "./step-progress-list";

const GB = 1024 * 1024 * 1024;

function formatGb(bytes: number, locale: Locale): string {
  const gb = bytes / GB;
  const digits = gb >= 100 ? 0 : 1;
  return gb.toLocaleString(locale, {
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
    useGrouping: false,
  });
}

function formatPlatform(platform: ComputerFixture["platform"]): string {
  switch (platform) {
    case "darwin_arm64":
      return "macOS (Apple Silicon)";
    case "darwin_x86_64":
      return "macOS (Intel)";
    case "linux_x86_64":
      return "Linux (x86_64)";
    case "linux_arm64":
      return "Linux (ARM64)";
    case "windows_x86_64":
      return "Windows (x86_64)";
  }
}

function buildDiagnosticsText(computer: ComputerFixture, locale: Locale = getLocale()): string {
  const lines = [
    m.computers_computer_name_id({ name: computer.name, id: computer.id }, { locale }),
    m.computers_status_status({ status: computer.status }, { locale }),
    m.computers_version_version({ version: computer.version }, { locale }),
    m.computers_platform_platform({ platform: computer.platform }, { locale }),
    m.computers_last_connected_last_connected_label_10(
      {
        last_connected_label: computer.lastConnectedLabel,
      },
      { locale }
    ),
  ];
  if (computer.diagnosis) {
    lines.push(
      m.computers_failing_step_failing_step(
        { failing_step: computer.diagnosis.failingStep },
        { locale }
      )
    );
    lines.push(
      m.computers_error_code_message(
        {
          code: computer.diagnosis.code,
          message: computer.diagnosis.message,
        },
        { locale }
      )
    );
    for (const step of computer.diagnosis.steps) {
      lines.push(`  [${step.status}] ${step.label}: ${step.message ?? "—"}`);
    }
  }
  return lines.join("\n");
}

export interface ComputerDetailsStatusTabProps {
  computer: ComputerFixture;
  /** The projects that this computer can add to the other one. */
  projectsContent?: ReactNode;
  onSelectTab?: (tab: "routes" | "permissions" | "providers" | "update") => void;
  onRetry?: () => void;
}

/**
 * Status tab of `ComputerDetailsPanel` (`_uiux.md` U7):
 * - Keeps only what isn't in the header or sibling tabs: alerts, capacity meters,
 *   flat `StepProgressList` connection check/diagnosis, and a collapsed `About` fold.
 */
export function ComputerDetailsStatusTab({
  computer,
  projectsContent,
  onSelectTab,
  onRetry,
}: ComputerDetailsStatusTabProps) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-5" data-slot="computer-details-status-tab">
      {computer.attentionReason ? (
        <Alert variant="warning">
          <TriangleAlert aria-hidden="true" />
          <AlertTitle>{computer.attentionReason.summary}</AlertTitle>
          <AlertDescription className="flex flex-col gap-2.5">
            <p>{computer.attentionReason.detail}</p>
            {computer.attentionReason.command ? (
              <CodeBlock
                code={computer.attentionReason.command}
                copyable
                density="compact"
                language="bash"
                showPrompt
              />
            ) : null}
            {computer.attentionReason.kind === "provider_signed_out" && onSelectTab ? (
              <Button
                className="w-fit"
                onClick={() => onSelectTab("providers")}
                size="xs"
                type="button"
                variant="secondary"
              >
                {m.computers_open_providers({}, { locale })}
              </Button>
            ) : null}
          </AlertDescription>
        </Alert>
      ) : null}

      {computer.status === "incompatible" && onSelectTab ? (
        <Alert variant="warning">
          <TriangleAlert aria-hidden="true" />
          <AlertTitle>
            {m.computers_needs_an_update({ name: computer.name }, { locale })}
          </AlertTitle>
          <AlertDescription className="flex flex-col gap-2">
            <span>
              {m.computers_update_to_reach_this_app({ version: computer.version }, { locale })}
            </span>
            <Button
              className="w-fit"
              onClick={() => onSelectTab("update")}
              size="xs"
              type="button"
              variant="secondary"
            >
              {m.computers_open_update({}, { locale })}
            </Button>
          </AlertDescription>
        </Alert>
      ) : null}

      {computer.diagnosis ? (
        <ComputerConnectionDiagnosis
          computer={computer}
          diagnosis={computer.diagnosis}
          onRetry={onRetry}
        />
      ) : null}

      <ComputerCapacity computer={computer} />

      {!computer.diagnosis ? <ComputerConnectionCheck computer={computer} /> : null}

      {projectsContent}

      <section className="border-t border-line-soft pt-3">
        <Disclosure label={m.computers_about({}, { locale })} variant="inline">
          <div className="flex flex-col divide-y divide-line-soft">
            {computer.model ? (
              <PropertyRow label={m.computers_model({}, { locale })}>{computer.model}</PropertyRow>
            ) : null}
            <PropertyRow label={m.computers_version({}, { locale })}>
              CompozyOS {computer.version}
            </PropertyRow>
            <PropertyRow label={m.computers_platform({}, { locale })}>
              {formatPlatform(computer.platform)}
            </PropertyRow>
            <PropertyRow label={m.computers_added_via({}, { locale })}>
              {computer.originKind === "ssh" ? "SSH" : m.computers_account_link({}, { locale })}
            </PropertyRow>
            <PropertyRow label={m.computers_computer_id({}, { locale })}>
              <MonoId copy preserveCase value={computer.id} />
            </PropertyRow>
          </div>
        </Disclosure>
      </section>
    </div>
  );
}

/** Reports only what the daemon knows: the checks pass on an open link, and no link means no result. */
function ComputerConnectionCheck({ computer }: { computer: ComputerFixture }) {
  const locale = useLocale();

  const { status } = computer;
  const passed = status === "connected" || status === "needs_attention";
  if (!passed && status !== "connecting" && status !== "disabled") return null;

  return (
    <section
      className="flex flex-col gap-3 border-t border-line-soft pt-4"
      data-testid="computer-details-connection-check"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-small-body font-semibold text-fg-strong">
          {m.computers_connection_check({}, { locale })}
        </h3>
        {passed ? (
          <span className="text-meta text-success">
            {m.computers_all_4_checks_passed({}, { locale })}
          </span>
        ) : null}
      </div>
      {status === "disabled" ? (
        <p className="text-meta text-muted-foreground">
          {m.computers_connection_not_checked_while_off({ name: computer.name }, { locale })}
        </p>
      ) : (
        <StepProgressList steps={buildConnectionCheckSteps(computer, passed, locale)} />
      )}
    </section>
  );
}

function ComputerConnectionDiagnosis({
  computer,
  diagnosis,
  onRetry,
}: Pick<ComputerDetailsStatusTabProps, "computer" | "onRetry"> & {
  diagnosis: NonNullable<ComputerFixture["diagnosis"]>;
}) {
  const locale = useLocale();

  const [retrying, setRetrying] = useState(false);
  useEffect(() => {
    if (!retrying) return;
    const timer = window.setTimeout(() => setRetrying(false), 1200);
    return () => window.clearTimeout(timer);
  }, [retrying]);

  const diagnosisSteps: StepProgressItem[] = diagnosis.steps.map(step => ({
    id: step.step,
    title: step.label,
    status: step.status,
    detail: step.at,
    caption: step.message,
  }));

  const handleRetry = () => {
    setRetrying(true);
    onRetry?.();
    toast.message(m.computers_retrying_connection_to_name({ name: computer.name }, { locale }));
  };

  const handleCopyDiagnostics = async () => {
    if (await writeClipboard(buildDiagnosticsText(computer, locale))) {
      toast.success(m.computers_diagnostics_copied_to_clipboard({}, { locale }));
    } else {
      toast.error(m.computers_couldnt_copy_diagnostics({}, { locale }));
    }
  };

  return (
    <section className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-small-body font-semibold text-fg-strong">
          {m.computers_connection_diagnosis({}, { locale })}
        </h3>
        {diagnosis.retryInSeconds ? (
          <span className="text-meta text-muted-foreground tabular-nums">
            {m.computers_retrying_in({}, { locale })}
            {diagnosis.retryInSeconds}s
            {diagnosis.attempt
              ? m.computers_attempt_attempt({ attempt: diagnosis.attempt }, { locale })
              : ""}
          </span>
        ) : null}
      </div>

      <StepProgressList data-testid="computer-details-diagnosis-steps" steps={diagnosisSteps} />

      {diagnosis.whatToTry?.length ? (
        <div className="flex flex-col gap-1.5 pt-1">
          <h4 className="eyebrow text-subtle">{m.computers_what_to_try({}, { locale })}</h4>
          <ol className="flex list-decimal flex-col gap-1.5 pl-4 text-meta text-muted-foreground">
            {diagnosis.whatToTry.map(tip => (
              <li key={tip}>{tip}</li>
            ))}
          </ol>
        </div>
      ) : null}

      <div className="flex flex-wrap items-center gap-2 pt-0.5">
        <Button
          disabled={retrying}
          onClick={handleRetry}
          size="sm"
          type="button"
          variant="secondary"
        >
          {retrying ? <Spinner className="size-3.5" /> : <RefreshCw aria-hidden="true" />}
          {retrying ? m.computers_retrying({}, { locale }) : m.computers_retry_now({}, { locale })}
        </Button>
        <Button
          onClick={() => void handleCopyDiagnostics()}
          size="sm"
          type="button"
          variant="ghost"
        >
          <Copy aria-hidden="true" />
          {m.computers_copy_diagnostics({}, { locale })}
        </Button>
      </div>
    </section>
  );
}

function ComputerCapacity({ computer }: { computer: ComputerFixture }) {
  const locale = useLocale();

  const load = computer.load && !computer.load.stale ? computer.load : null;
  const cpuPct = load ? Math.max(0, Math.min(100, Math.round(load.cpuUtil * 100))) : null;
  const memUsedBytes = load ? Math.max(0, load.memTotalBytes - load.memAvailableBytes) : 0;
  const memPct =
    load && load.memTotalBytes > 0
      ? Math.max(0, Math.min(100, Math.round((memUsedBytes / load.memTotalBytes) * 100)))
      : null;

  return (
    <section className="flex flex-col gap-3 border-t border-line-soft pt-4 first:border-t-0 first:pt-0">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-small-body font-semibold text-fg-strong">
          {m.computers_capacity({}, { locale })}
        </h3>
        {load ? (
          <ComputerLoadMeter computerName={computer.name} load={load} />
        ) : (
          <span className="text-meta text-faint">{m.computers_unsampled({}, { locale })}</span>
        )}
      </div>

      {load && cpuPct !== null && memPct !== null ? (
        <div className="flex flex-col gap-3">
          <Progress tone="brand" value={cpuPct}>
            <ProgressLabel className="text-meta">CPU</ProgressLabel>
            <ProgressValue className="text-meta">
              {() =>
                m.computers_cpu_pct_cpu_count_cores(
                  { cpu_pct: cpuPct, cpu_count: load.cpuCount },
                  { locale }
                )
              }
            </ProgressValue>
          </Progress>
          <Progress tone="brand" value={memPct}>
            <ProgressLabel className="text-meta">
              {m.computers_memory({}, { locale })}
            </ProgressLabel>
            <ProgressValue className="text-meta">
              {() =>
                m.computers_format_gb_format_gb_1_gb_free(
                  {
                    format_gb: String(formatGb(load.memAvailableBytes, locale)),
                    format_gb_1: String(formatGb(load.memTotalBytes, locale)),
                  },
                  { locale }
                )
              }
            </ProgressValue>
          </Progress>
          <p className="text-badge text-faint tabular-nums">
            {m.computers_sampled({}, { locale })}
            {load.sampledAgoLabel}
            {m.computers_used_by_load_balancing_when_auto_is_on({}, { locale })}
          </p>
        </div>
      ) : (
        <p className="text-meta text-muted-foreground">
          {m.computers_no_live_cpu_or_memory_sample_available_last({}, { locale })}
          {computer.lastConnectedLabel}.
        </p>
      )}
    </section>
  );
}
