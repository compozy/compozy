import { AGENTS_BROWSER_PROFILE, browserKeys, browserProfileName } from "@/systems/browser";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_routes";
import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Button, ConfirmDialog, Input, Pill, toast } from "@compozy/ui";
import {
  Download,
  Eraser,
  Globe,
  Lock,
  Plus,
  Trash2,
  UserRound,
  Users,
  X,
} from "@compozy/ui/icons";
import { BrowserProfileConfirm, useProfileActionScope } from "@/systems/browser";
import { SettingRow, SettingsGroup } from "@/systems/settings";
import type { BrowserProfile, BrowserScope, BrowserSettingsApi } from "./-browser-settings-api";
import { BrowserSettingLabel } from "./-browser-setting-label";
import { BrowserCookieImportDialog } from "./-browser-cookie-import-dialog";

type Action = { kind: "clear" | "delete"; profile: BrowserProfile };
interface Props {
  api: BrowserSettingsApi;
  profiles: BrowserProfile[];
  scope: BrowserScope;
  viewer: boolean;
  importDisabled: boolean;
  cookiePreference?: React.ReactNode;
}

export function BrowserProfiles({
  api,
  profiles,
  scope,
  viewer,
  importDisabled,
  cookiePreference,
}: Props) {
  const locale = useLocale();

  const client = useQueryClient();
  const [draft, setDraft] = useState<string | null>(null);
  const [selected, setSelected] = useState<Action | null>(null);
  const [importing, setImporting] = useState(false);
  const persistent = profiles.flatMap(p =>
    p.kind === "persistent" && p.id !== "incognito"
      ? [{ ...p, name: browserProfileName(p.id, p.name, locale) }]
      : []
  );
  const count = persistent.filter(
    p => p.id !== "default" && p.id !== AGENTS_BROWSER_PROFILE
  ).length;
  const limit = count >= 24;
  const refresh = () => client.invalidateQueries({ queryKey: browserKeys.profile(scope) });
  const change = useMutation({
    mutationFn: ({ kind, profile }: Action) =>
      kind === "clear" ? api.clearProfile(profile.id) : api.deleteProfile(profile.id),
    onSuccess: async (_, action) => {
      await refresh();
      setSelected(null);
      if (action.kind === "clear")
        toast.success(
          m.web_routes_cleared_cookies_and_cache_for_profile(
            { profile: action.profile.name },
            { locale }
          )
        );
    },
  });
  function cancelChange() {
    if (change.isPending) return;
    change.reset();
    setSelected(null);
  }
  return (
    <SettingsGroup
      title={
        <BrowserSettingLabel icon={Users}>
          {m.web_routes_profiles_and_sign_ins({}, { locale })}
        </BrowserSettingLabel>
      }
      description={
        limit
          ? m.web_routes_this_workspace_has_24_named_profiles_delete_one({}, { locale })
          : m.web_routes_each_persistent_profile_keeps_its_own_cookies_and({}, { locale })
      }
      action={
        <div className="flex items-center gap-2">
          <Pill size="xs">{count} / 24</Pill>
          {!viewer && (
            <Button
              size="sm"
              variant="secondary"
              disabled={limit || draft !== null}
              onClick={() => setDraft("")}
            >
              <Plus />
              {m.web_routes_create_profile({}, { locale })}
            </Button>
          )}
        </div>
      }
    >
      {cookiePreference}
      {!viewer && draft !== null && (
        <ProfileName
          scope={scope}
          api={api}
          draft={draft}
          setDraft={setDraft}
          limit={limit}
          profiles={profiles}
        />
      )}
      {!viewer && (
        <CookieImportRow
          importDisabled={importDisabled}
          hasProfiles={persistent.length > 0}
          onImport={() => setImporting(true)}
        />
      )}
      {persistent.map(profile => (
        <PersistentProfileRow
          key={profile.id}
          profile={profile}
          viewer={viewer}
          onAction={setSelected}
        />
      ))}
      <SettingRow
        label={
          <BrowserSettingLabel icon={Lock}>
            {m.web_routes_incognito({}, { locale })}
          </BrowserSettingLabel>
        }
        description={m.web_routes_browser_discards_site_data_when_the_last_tab({}, { locale })}
        control={<Pill size="xs">{m.web_routes_temporary({}, { locale })}</Pill>}
      />
      {!viewer && selected?.kind === "clear" && (
        <ProfileConfirmation
          scope={scope}
          profile={selected.profile}
          pending={change.isPending}
          error={change.error?.message}
          onCancel={cancelChange}
          onConfirm={() => change.mutate(selected)}
        />
      )}
      {!viewer && selected?.kind === "delete" && (
        <ConfirmDialog
          open
          title={m.web_routes_delete_profile_question(
            { profile: selected.profile.name },
            { locale }
          )}
          description={m.web_routes_browser_deletes_this_profile_and_all_of_its({}, { locale })}
          tone="destructive"
          confirmIcon={Trash2}
          confirmLabel={m.web_routes_delete_profile({}, { locale })}
          cancelLabel={m.web_routes_cancel({}, { locale })}
          isPending={change.isPending}
          error={change.error?.message}
          onOpenChange={open => {
            if (!open) cancelChange();
          }}
          onConfirm={() => change.mutate(selected)}
        />
      )}
      {!viewer && importing && !importDisabled && (
        <BrowserCookieImportDialog
          api={api}
          profiles={persistent}
          scope={scope}
          onClose={() => setImporting(false)}
        />
      )}
    </SettingsGroup>
  );
}

function CookieImportRow({
  importDisabled,
  hasProfiles,
  onImport,
}: {
  importDisabled: boolean;
  hasProfiles: boolean;
  onImport: () => void;
}) {
  const locale = useLocale();

  return (
    <SettingRow
      label={
        <BrowserSettingLabel icon={Globe}>
          {m.web_routes_import_cookies({}, { locale })}
        </BrowserSettingLabel>
      }
      description={
        importDisabled
          ? m.web_routes_cookie_import_is_disabled_on_this_computer({}, { locale })
          : m.web_routes_use_a_browser_profile_on_this_computer({}, { locale })
      }
      control={
        <div>
          <Button
            size="sm"
            variant="secondary"
            disabled={importDisabled || !hasProfiles}
            onClick={onImport}
          >
            <Download />
            {m.web_routes_import_cookies_from_another_browser({}, { locale })}
          </Button>
        </div>
      }
    />
  );
}

function PersistentProfileRow({
  profile,
  viewer,
  onAction,
}: {
  profile: BrowserProfile;
  viewer: boolean;
  onAction: (action: Action) => void;
}) {
  const locale = useLocale();

  return (
    <SettingRow
      label={
        <span className="flex items-center gap-2">
          <BrowserSettingLabel icon={UserRound}>{profile.name}</BrowserSettingLabel>
          {profile.id === "default" && (
            <Pill size="xs">{m.web_routes_default({}, { locale })}</Pill>
          )}
        </span>
      }
      description={
        profile.id === "default" ? m.web_routes_default_for_new_tabs({}, { locale }) : profile.id
      }
      control={
        !viewer && (
          <div className="flex items-center gap-1">
            <Button size="sm" variant="ghost" onClick={() => onAction({ kind: "clear", profile })}>
              <Eraser />
              {m.web_routes_clear_cookies_and_cache({}, { locale })}
            </Button>
            {profile.id !== "default" && (
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label={m.web_routes_delete_profile_label(
                  { profile: profile.name },
                  { locale }
                )}
                onClick={() => onAction({ kind: "delete", profile })}
              >
                <Trash2 />
              </Button>
            )}
          </div>
        )
      }
    />
  );
}

function ProfileConfirmation({
  scope,
  profile,
  pending,
  error,
  onCancel,
  onConfirm,
}: {
  scope: BrowserScope;
  profile: BrowserProfile;
  pending: boolean;
  error?: string;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const locale = useLocale();

  const preview = useProfileActionScope(scope, profile.id, true);
  const disabled = preview.count == null || Boolean(preview.error) || pending;
  return (
    <BrowserProfileConfirm
      clear
      profile={profile.id === "default" ? m.web_routes_default({}, { locale }) : profile.name}
      count={preview.count}
      disabled={disabled}
      pending={pending}
      error={error ?? preview.error}
      onClose={onCancel}
      onConfirm={() => {
        if (!disabled) onConfirm();
      }}
    />
  );
}

function ProfileName({
  scope,
  api,
  draft,
  setDraft,
  limit,
  profiles,
}: Pick<Props, "api" | "profiles" | "scope"> & {
  draft: string;
  setDraft: (value: string | null) => void;
  limit: boolean;
}) {
  const locale = useLocale();

  const client = useQueryClient();
  const create = useMutation({
    mutationFn: (name: string) => api.createProfile(name),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: browserKeys.profile(scope) });
      setDraft(null);
    },
  });
  const valid =
    draft &&
    /^[a-z0-9]+(-[a-z0-9]+)*$/.test(draft) &&
    draft.length <= 48 &&
    !["incognito", "default"].includes(draft) &&
    !profiles.some(p => p.id === draft);
  return (
    <SettingRow
      label={
        <BrowserSettingLabel icon={UserRound}>
          {m.web_routes_profile_name({}, { locale })}
        </BrowserSettingLabel>
      }
      description={m.web_routes_use_up_to_48_lowercase_letters_numbers_and({}, { locale })}
      error={
        draft && !valid
          ? m.web_routes_choose_a_unique_name_in_this_format({}, { locale })
          : create.error?.message
      }
      control={
        <div className="flex min-w-0 gap-1">
          <Input
            aria-label={m.web_routes_profile_name({}, { locale })}
            value={draft}
            maxLength={48}
            disabled={create.isPending}
            placeholder="checkout-qa"
            onChange={event => {
              create.reset();
              setDraft(event.target.value);
            }}
          />
          <Button
            size="sm"
            disabled={!valid || limit || create.isPending}
            onClick={() => create.mutate(draft)}
          >
            {m.web_routes_create({}, { locale })}
          </Button>
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label={m.web_routes_cancel_creation({}, { locale })}
            disabled={create.isPending}
            onClick={() => {
              create.reset();
              setDraft(null);
            }}
          >
            <X />
          </Button>
        </div>
      }
    />
  );
}
