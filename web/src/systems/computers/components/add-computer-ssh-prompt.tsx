import { computerInlineMessage } from "./computer-inline-message";
import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { Bot, Clock, Eye, LockKeyhole, ShieldAlert, ShieldCheck } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  CodeBlock,
  CopyIconButton,
  Field,
  FieldDescription,
  FieldLabel,
  Input,
  Pill,
} from "@compozy/ui";

import { KeyFingerprint } from "./key-fingerprint";

export interface AddComputerHostKeyCardProps {
  mode: "trust" | "changed";
  hostLabel: string;
  target: string;
  pinEntry?: string;
  keyType: string;
  fingerprint: string;
  previousFingerprint?: string;
  verifyCommand?: string;
  recoveryCommand?: string;
  onTrust?: () => void;
  onDecline?: () => void;
}

function splitFingerprintChunks(raw: string): string[] {
  const colonIdx = raw.indexOf(":");
  const body = colonIdx > 0 ? raw.slice(colonIdx + 1) : raw;
  const clean = body.replace(/\s+/g, "");
  const chunks: string[] = [];
  for (let i = 0; i < clean.length; i += 4) {
    chunks.push(clean.slice(i, i + 4));
  }
  return chunks;
}

function FingerprintPinCell({ label, value }: { label: string; value: string }) {
  const locale = useLocale();

  const chunks = splitFingerprintChunks(value);
  return (
    <div className="flex flex-col gap-1.5 px-3 py-2.5">
      <div className="flex items-center justify-between gap-2">
        <span className="eyebrow text-subtle">{label}</span>
        <CopyIconButton
          className="size-6 shrink-0 text-subtle hover:text-fg"
          copiedLabel={m.computers_fingerprint_copied({}, { locale })}
          copiedToastLabel={m.computers_fingerprint_copied({}, { locale })}
          copyLabel={m.computers_copy_value_fingerprint(
            { value: String(label.toLowerCase()) },
            { locale }
          )}
          value={value}
        />
      </div>
      <div
        dir="ltr"
        className="grid grid-cols-3 gap-x-2.5 gap-y-0.5 font-mono text-mono-id tracking-wide text-fg tabular-nums select-all"
        title={value}
      >
        {chunks.map((chunk, idx) => (
          <span key={`${idx}-${chunk}`}>{chunk}</span>
        ))}
      </div>
    </div>
  );
}

/**
 * Anchored inline host-key prompt directly beneath the active `Connecting over SSH` step:
 * - `trust`: left-ruled inline prompt with a single framed fingerprint block (no nested card)
 * - `changed`: blocked warning (`ssh_host_key_changed`) with pinned vs observed fingerprints
 *   from the same pin entry and the exact recovery command (no Replace action, Q8)
 */
export function AddComputerHostKeyCard({
  mode,
  hostLabel,
  target,
  pinEntry,
  keyType,
  fingerprint,
  previousFingerprint,
  verifyCommand = "ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub",
  recoveryCommand,
  onTrust,
  onDecline,
}: AddComputerHostKeyCardProps) {
  const locale = useLocale();

  if (mode === "changed") {
    return (
      <div
        className="@container/pin flex flex-col gap-3 wrap-anywhere"
        data-slot="ssh-host-key-changed-card"
      >
        <Alert variant="destructive">
          <ShieldAlert aria-hidden="true" />
          <AlertTitle>{m.computers_ssh_host_changed({ host: hostLabel }, { locale })}</AlertTitle>
          <AlertDescription>
            {m.computers_compozyos_blocked_this_connection_to_protect_your_credentials(
              {},
              { locale }
            )}{" "}
            <span className="wrap-anywhere font-mono text-mono-id text-fg">{target}</span>
            {m.computers_before_clearing_the_old_pin({}, { locale })}
          </AlertDescription>
        </Alert>

        <div className="overflow-hidden rounded-md border border-line bg-code-bg divide-y divide-line-soft wrap-anywhere">
          <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-eyebrow">
            <span className="text-subtle">
              {m.computers_pin_entry({}, { locale })}
              <span className="font-mono text-mono-id text-fg">{pinEntry ?? target}</span>
            </span>
            <span className="font-mono text-micro text-faint">{keyType} · SHA256</span>
          </div>
          <div className="grid grid-cols-1 divide-y divide-line-soft @md/pin:grid-cols-2 @md/pin:divide-x @md/pin:divide-y-0">
            {previousFingerprint ? (
              <FingerprintPinCell
                label={m.computers_pinned({}, { locale })}
                value={previousFingerprint}
              />
            ) : null}
            <FingerprintPinCell label={m.computers_observed({}, { locale })} value={fingerprint} />
          </div>
        </div>

        <div className="flex flex-col gap-2">
          <p className="text-meta text-muted-foreground">
            {m.computers_check_the_host_key_on({}, { locale })}
            {hostLabel}
            {m.computers_then_remove_the_old_pin_and_retry({}, { locale })}
          </p>
          <CodeBlock code={verifyCommand} copyable density="compact" language="bash" showPrompt />
          {recoveryCommand ? (
            <CodeBlock
              code={recoveryCommand}
              copyable
              density="compact"
              language="bash"
              showPrompt
            />
          ) : null}
        </div>
      </div>
    );
  }

  return (
    <div
      className="flex flex-col gap-2.5 border-s-2 border-warning ps-3.5 py-0.5 wrap-anywhere"
      data-slot="ssh-host-key-trust-card"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-small-body font-medium text-fg-strong">
          {m.computers_trust_this_host({}, { locale })}
        </span>
        <span className="font-mono text-mono-id text-muted-foreground">{target}</span>
      </div>
      <p className="text-meta text-muted-foreground">
        {m.computers_compozyos_hasnt_connected_to({}, { locale })}
        <span className="font-medium text-fg">{hostLabel}</span>{" "}
        {m.computers_before_confirm_this_fingerprint_matches_the_computer_you({}, { locale })}
      </p>
      <KeyFingerprint
        columns={3}
        label={m.computers_key_type_sha256_fingerprint({ key_type: keyType }, { locale })}
        layout="grid"
        value={fingerprint}
      />
      <div className="flex flex-wrap items-center justify-end gap-2 pt-0.5">
        <Button onClick={onDecline} size="sm" type="button" variant="outline">
          {m.computers_decline({}, { locale })}
        </Button>
        <Button onClick={onTrust} size="sm" type="button">
          <ShieldCheck aria-hidden="true" />
          {m.computers_trust_and_continue({}, { locale })}
        </Button>
      </div>
    </div>
  );
}

function formatCountdown(seconds: number): string {
  const clamped = Math.max(0, seconds);
  const mins = Math.floor(clamped / 60);
  const secs = clamped % 60;
  return `${mins}:${String(secs).padStart(2, "0")}`;
}

export interface AddComputerSecretCardProps {
  target: string;
  promptLabel?: string;
  countdownSeconds: number;
  /** Non-empty when an agent started setup and handed off the secret prompt to the operator. */
  agentSessionTitle?: string | null;
  errorMessage?: string | null;
  onSubmit?: (secret: string) => void;
  onRetry?: () => void;
  onCancel?: () => void;
}

/**
 * Anchored inline SSH password / 2FA prompt directly beneath the active
 * `Connecting over SSH` step (`_uiux.md` U2, `research-references` §2 Screen 03).
 */
export function AddComputerSecretCard({
  target,
  promptLabel,
  countdownSeconds,
  agentSessionTitle,
  errorMessage,
  onSubmit,
  onRetry,
  onCancel,
}: AddComputerSecretCardProps) {
  const locale = useLocale();

  const [value, setValue] = useState("");
  const [revealed, setRevealed] = useState(false);
  const expired = countdownSeconds <= 0;

  const handleSubmit = (event: React.FormEvent) => {
    event.preventDefault();
    if (expired || !value.trim()) return;
    const secret = value;
    setValue("");
    setRevealed(false);
    onSubmit?.(secret);
  };

  return (
    <div
      className={
        expired
          ? "flex flex-col gap-2.5 border-s-2 border-warning ps-3.5 py-0.5 wrap-anywhere"
          : "flex flex-col gap-2.5 border-s-2 border-line-strong ps-3.5 py-0.5 wrap-anywhere"
      }
      data-slot="ssh-secret-prompt-card"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-small-body font-medium text-fg-strong">
          {promptLabel ?? m.computers_ssh_password_or_verification_code({}, { locale })}
        </span>
        <Pill className="tabular-nums" size="xs" tone={expired ? "warning" : "neutral"}>
          <Clock aria-hidden="true" className="size-3" />
          {expired ? m.computers_expired({}, { locale }) : formatCountdown(countdownSeconds)}
        </Pill>
      </div>

      {agentSessionTitle ? (
        <div className="flex items-start gap-2 rounded-md border border-line-soft bg-sunken px-3 py-2 text-meta text-fg">
          <Bot aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-subtle" />
          <span>
            {computerInlineMessage(
              session => m.computers_secret_request({ session }, { locale }),
              <span className="font-medium">{agentSessionTitle}</span>
            )}
          </span>
        </div>
      ) : null}

      {expired ? (
        <div className="flex flex-col gap-2.5">
          <p className="text-small-body text-warning">
            {m.computers_this_ssh_prompt_timed_out_before_it_was({}, { locale })}{" "}
            <span className="font-mono text-mono-id">{target}</span>.
          </p>
          <div className="flex items-center justify-end gap-2">
            <Button onClick={onCancel} size="sm" type="button" variant="outline">
              {m.computers_cancel({}, { locale })}
            </Button>
            <Button onClick={onRetry} size="sm" type="button">
              {m.computers_retry_connection({}, { locale })}
            </Button>
          </div>
        </div>
      ) : (
        <form className="flex flex-col gap-2.5" onSubmit={handleSubmit}>
          <Field>
            <FieldLabel htmlFor="add-computer-ssh-secret">
              {m.computers_password_or_code_for({}, { locale })}{" "}
              <span className="font-mono text-mono-id text-muted-foreground">{target}</span>
            </FieldLabel>
            <div className="flex items-center gap-2">
              <div className="relative flex-1">
                <Input
                  autoComplete="off"
                  className="pr-9"
                  id="add-computer-ssh-secret"
                  onChange={event => setValue(event.target.value)}
                  placeholder={m.computers_enter_password_or_one_time_code({}, { locale })}
                  type={revealed ? "text" : "password"}
                  value={value}
                />
                <Button
                  aria-label={
                    revealed
                      ? m.computers_hide_value({}, { locale })
                      : m.computers_show_value({}, { locale })
                  }
                  className="absolute top-1/2 right-1 -translate-y-1/2"
                  onClick={() => setRevealed(current => !current)}
                  size="icon-xs"
                  type="button"
                  variant="ghost"
                >
                  <Eye aria-hidden="true" className="size-3.5 text-subtle" />
                </Button>
              </div>
              <Button disabled={!value.trim()} size="sm" type="submit">
                {m.computers_continue({}, { locale })}
              </Button>
            </div>
            <FieldDescription className="flex items-center gap-1.5">
              <LockKeyhole aria-hidden="true" className="size-3 shrink-0 text-faint" />
              <span>{m.computers_entered_only_on_your_screen_sent_to_your({}, { locale })}</span>
            </FieldDescription>
          </Field>
          {errorMessage ? (
            <p className="text-meta text-destructive" role="alert">
              {errorMessage}
            </p>
          ) : null}
        </form>
      )}
    </div>
  );
}
