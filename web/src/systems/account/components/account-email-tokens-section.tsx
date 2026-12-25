import * as m from "@compozy/i18n/messages/account";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { Check, Copy, KeyRound, Plus } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  dialogShellClass,
  Empty,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  Field,
  FieldDescription,
  FieldLabel,
  Input,
  KindIcon,
  ListingRow,
  MonoId,
  Switch,
  toast,
  writeClipboard,
} from "@compozy/ui";

import type { AccountTokenFixture } from "@/systems/computers/mocks/remote-computers-fixtures";
import type { CreatedAccountTokenFixture } from "@/systems/computers/mocks/remote-computers-fixtures-lane-a";
import { SettingRow } from "@/systems/settings/components/setting-row";
import { SettingsGroup } from "@/systems/settings/components/settings-group";

export interface AccountEmailSectionProps {
  marketingOptIn: boolean;
  disabled?: boolean;
  onToggleMarketingOptIn: (next: boolean) => void;
}

/**
 * Settings → Account → Email (`_uiux.md` U3, US-028 AC-1):
 * single marketing preference switch; transactional email is never listed.
 */
export function AccountEmailSection({
  marketingOptIn,
  disabled = false,
  onToggleMarketingOptIn,
}: AccountEmailSectionProps) {
  const locale = useLocale();

  return (
    <SettingsGroup data-testid="account-email" title={m.account_email({}, { locale })}>
      <SettingRow
        control={
          <Switch
            aria-label={m.account_product_news_and_offers({}, { locale })}
            checked={marketingOptIn}
            disabled={disabled}
            onCheckedChange={onToggleMarketingOptIn}
            size="sm"
          />
        }
        description={m.account_whats_new_in_compozyos_tips_and_occasional_offers({}, { locale })}
        label={m.account_product_news_and_offers({}, { locale })}
      />
    </SettingsGroup>
  );
}

export interface AccountTokensSectionProps {
  tokens: readonly AccountTokenFixture[];
  revokingTokenId?: string | null;
  onCreateToken: () => void;
  onRevokeToken: (token: AccountTokenFixture) => void;
}

/**
 * Settings → Account → Account tokens (`_uiux.md` U3, US-029):
 * local-only tokens for CI and ephemeral environments.
 */
export function AccountTokensSection({
  tokens,
  revokingTokenId = null,
  onCreateToken,
  onRevokeToken,
}: AccountTokensSectionProps) {
  const locale = useLocale();

  return (
    <SettingsGroup
      action={
        <Button onClick={onCreateToken} size="sm" type="button" variant="secondary">
          <Plus aria-hidden="true" />
          {m.account_create_token({}, { locale })}
        </Button>
      }
      data-testid="account-tokens"
      description={
        <>
          {m.account_sign_in_ci_and_throwaway_environments_with({}, { locale })}{" "}
          <code dir="ltr" className="font-mono text-form-hint text-fg">
            COMPOZY_ACCOUNT_TOKEN
          </code>
          {m.account_unlocks_local_use_only({}, { locale })}
        </>
      }
      title={
        tokens.length > 0
          ? m.account_account_tokens_length({ length: tokens.length }, { locale })
          : m.account_account_tokens({}, { locale })
      }
    >
      {tokens.length === 0 ? (
        <Empty
          action={
            <Button onClick={onCreateToken} size="sm" type="button" variant="secondary">
              <Plus aria-hidden="true" />
              {m.account_create_token({}, { locale })}
            </Button>
          }
          className="px-6 py-8"
          description={m.account_create_a_token_for_ci_jobs_or_containers({}, { locale })}
          fill={false}
          icon={KeyRound}
          size="compact"
          title={m.account_no_account_tokens({}, { locale })}
        />
      ) : (
        tokens.map(token => (
          <ListingRow
            className="min-h-14 py-3"
            data-token-id={token.id}
            interactive={false}
            key={token.id}
          >
            <ListingRow.Icon>
              <KindIcon aria-hidden="true" icon={KeyRound} size="sm" tone="muted" />
            </ListingRow.Icon>

            <ListingRow.Main className="@max-md/listing-row:col-span-2">
              <ListingRow.Name>
                <ListingRow.Title className="wrap-anywhere whitespace-normal">
                  {token.name}
                </ListingRow.Title>
              </ListingRow.Name>
              <ListingRow.Meta className="mt-1">
                {token.createdLabel ? (
                  <>
                    <span>
                      {m.account_created({}, { locale })}
                      {token.createdLabel}
                    </span>
                    <ListingRow.MetaDot />
                  </>
                ) : null}
                <span>
                  {token.lastUsedLabel
                    ? m.account_last_used_last_used_label(
                        { last_used_label: token.lastUsedLabel },
                        { locale }
                      )
                    : m.account_never_used({}, { locale })}
                </span>
                <ListingRow.MetaDot />
                <MonoId value={token.id} />
              </ListingRow.Meta>
            </ListingRow.Main>

            <ListingRow.Trail className="min-w-0 justify-end @max-md/listing-row:col-span-full">
              <Button
                disabled={revokingTokenId === token.id}
                onClick={() => onRevokeToken(token)}
                size="sm"
                type="button"
                variant="outline"
              >
                {m.account_revoke({}, { locale })}
              </Button>
            </ListingRow.Trail>
          </ListingRow>
        ))
      )}
    </SettingsGroup>
  );
}

export interface AccountCreateTokenDialogProps {
  open: boolean;
  isPending?: boolean;
  error?: string | null;
  onClose: () => void;
  onCreate: (name: string) => void;
}

/** Prompts for a short name before generating an account token. */
export function AccountCreateTokenDialog({
  open,
  isPending = false,
  error = null,
  onClose,
  onCreate,
}: AccountCreateTokenDialogProps) {
  const locale = useLocale();

  const [name, setName] = useState("");

  if (!open) return null;

  const trimmed = name.trim();

  const handleSubmit = (event: React.FormEvent) => {
    event.preventDefault();
    if (!trimmed || isPending) return;
    onCreate(trimmed);
    setName("");
  };

  return (
    <Dialog
      onOpenChange={next => {
        if (!next) onClose();
      }}
      open={open}
    >
      <DialogContent
        className={dialogShellClass("sm")}
        data-testid="account-create-token-dialog"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          description={m.account_use_account_tokens_in_ci_or_ephemeral_environments({}, { locale })}
          icon={KeyRound}
          onClose={onClose}
          title={m.account_create_account_token({}, { locale })}
        />
        <form onSubmit={handleSubmit}>
          <EntityDialogBody>
            <Field>
              <FieldLabel htmlFor="account-token-name">
                {m.account_token_name({}, { locale })}
              </FieldLabel>
              <Input
                autoComplete="off"
                id="account-token-name"
                onChange={event => setName(event.target.value)}
                placeholder="ci"
                value={name}
              />
              <FieldDescription>
                {m.account_helps_you_identify_which_environment_uses_this_token({}, { locale })}
              </FieldDescription>
            </Field>
            {error ? (
              <Alert className="mt-3" variant="destructive">
                <AlertDescription>{error}</AlertDescription>
              </Alert>
            ) : null}
          </EntityDialogBody>
          <EntityDialogFooter
            cancelLabel={m.account_cancel({}, { locale })}
            hint={m.account_unlocks_local_use_only_9({}, { locale })}
            onCancel={onClose}
            onPrimary={() => {
              if (!trimmed || isPending) return;
              onCreate(trimmed);
              setName("");
            }}
            primaryDisabled={!trimmed || isPending}
            primaryLabel={m.account_create_token({}, { locale })}
          />
        </form>
      </DialogContent>
    </Dialog>
  );
}

export interface AccountTokenCreatedDialogProps {
  createdToken: CreatedAccountTokenFixture | null;
  onClose: () => void;
}

/**
 * One-time reveal dialog after creating an account token (`_uiux.md` U3, US-029 AC-1):
 * shows the secret once with Copy and exact local-only guidance.
 */
export function AccountTokenCreatedDialog({
  createdToken,
  onClose,
}: AccountTokenCreatedDialogProps) {
  const locale = useLocale();

  const [copied, setCopied] = useState(false);

  if (!createdToken) return null;

  // The secret shows one time only, so a copy that failed must never read as done.
  const handleCopy = async () => {
    const written = await writeClipboard(createdToken.token);
    setCopied(written);
    if (written) toast.success(m.account_account_token_copied({}, { locale }));
    else toast.error(m.account_couldnt_copy_the_token({}, { locale }));
  };

  return (
    <Dialog
      onOpenChange={next => {
        if (!next) onClose();
      }}
      open
    >
      <DialogContent
        className={dialogShellClass("sm")}
        data-testid="account-token-created-dialog"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          description={m.account_token_name_is_ready_copy_it_now_it(
            { name: createdToken.name },
            { locale }
          )}
          icon={KeyRound}
          onClose={onClose}
          title={m.account_account_token_created({}, { locale })}
        />

        <EntityDialogBody className="flex flex-col gap-4">
          <div className="flex items-center justify-between gap-2 rounded-md border border-line bg-code-bg px-3 py-2.5">
            <code className="min-w-0 flex-1 font-mono text-small-body break-all text-fg-strong select-all">
              {createdToken.token}
            </code>
            <Button
              className="shrink-0"
              onClick={() => void handleCopy()}
              size="sm"
              type="button"
              variant="secondary"
            >
              {copied ? <Check aria-hidden="true" /> : <Copy aria-hidden="true" />}
              {copied ? m.account_copied({}, { locale }) : m.account_copy({}, { locale })}
            </Button>
          </div>

          <Alert variant="info">
            <AlertDescription>
              {m.account_use_it_with({}, { locale })}
              <code className="font-mono text-fg">COMPOZY_ACCOUNT_TOKEN</code>
              {m.account_it_unlocks_local_use_only({}, { locale })}
            </AlertDescription>
          </Alert>
        </EntityDialogBody>

        <DialogFooter className="min-h-editor-footer items-center" variant="ruled">
          <Button onClick={onClose} type="button">
            {m.account_done({}, { locale })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
