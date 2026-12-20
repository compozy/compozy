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
  workspaceName: string;
  viewer: boolean;
  importDisabled: boolean;
  cookiePreference?: React.ReactNode;
}

export function BrowserProfiles({
  api,
  profiles,
  scope,
  workspaceName,
  viewer,
  importDisabled,
  cookiePreference,
}: Props) {
  const client = useQueryClient();
  const [draft, setDraft] = useState<string | null>(null);
  const [selected, setSelected] = useState<Action | null>(null);
  const [importing, setImporting] = useState(false);
  const persistent = profiles.filter(p => p.kind === "persistent" && p.id !== "incognito");
  const count = persistent.filter(p => p.id !== "default").length;
  const limit = count >= 24;
  const refresh = () => client.invalidateQueries({ queryKey: api.profiles.queryKey });
  const change = useMutation({
    mutationFn: ({ kind, profile }: Action) =>
      kind === "clear" ? api.clearProfile(profile.id) : api.deleteProfile(profile.id),
    onSuccess: async (_, action) => {
      await refresh();
      setSelected(null);
      if (action.kind === "clear")
        toast.success("Cleared cookies and cache for " + action.profile.name);
    },
  });
  function cancelChange() {
    if (change.isPending) return;
    change.reset();
    setSelected(null);
  }
  return (
    <SettingsGroup
      title={<BrowserSettingLabel icon={Users}>Profiles and sign-ins</BrowserSettingLabel>}
      description={
        limit
          ? "This workspace has 24 named profiles. Delete one to create another."
          : "Each persistent profile keeps its own cookies and site data."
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
              Create profile
            </Button>
          )}
        </div>
      }
    >
      {cookiePreference}
      {!viewer && draft !== null && (
        <ProfileName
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
        label={<BrowserSettingLabel icon={Lock}>Incognito</BrowserSettingLabel>}
        description="Browser discards site data when the last tab closes."
        control={<Pill size="xs">Temporary</Pill>}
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
          title={"Delete " + selected.profile.name + "?"}
          description="Browser deletes this profile and all of its site data. You cannot undo this action."
          tone="destructive"
          confirmIcon={Trash2}
          confirmLabel="Delete profile"
          cancelLabel="Cancel"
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
          workspaceName={workspaceName}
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
  return (
    <SettingRow
      label={<BrowserSettingLabel icon={Globe}>Import cookies</BrowserSettingLabel>}
      description={
        importDisabled
          ? "Cookie import is disabled on this computer."
          : "Use a browser profile on this computer."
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
            Import cookies from another browser…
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
  return (
    <SettingRow
      label={
        <span className="flex items-center gap-2">
          <BrowserSettingLabel icon={UserRound}>{profile.name}</BrowserSettingLabel>
          {profile.id === "default" && <Pill size="xs">Default</Pill>}
        </span>
      }
      description={profile.id === "default" ? "Default for new tabs" : profile.id}
      control={
        !viewer && (
          <div className="flex items-center gap-1">
            <Button size="sm" variant="ghost" onClick={() => onAction({ kind: "clear", profile })}>
              <Eraser />
              Clear cookies and cache
            </Button>
            {profile.id !== "default" && (
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label={"Delete " + profile.name}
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
  const preview = useProfileActionScope(scope, profile.id, true);
  const disabled = preview.count == null || Boolean(preview.error) || pending;
  return (
    <BrowserProfileConfirm
      clear
      profile={profile.id === "default" ? "Default" : profile.name}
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
  api,
  draft,
  setDraft,
  limit,
  profiles,
}: Pick<Props, "api" | "profiles"> & {
  draft: string;
  setDraft: (value: string | null) => void;
  limit: boolean;
}) {
  const client = useQueryClient();
  const create = useMutation({
    mutationFn: (name: string) => api.createProfile(name),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: api.profiles.queryKey });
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
      label={<BrowserSettingLabel icon={UserRound}>Profile name</BrowserSettingLabel>}
      description="Use up to 48 lowercase letters, numbers and hyphens."
      error={draft && !valid ? "Choose a unique name in this format." : create.error?.message}
      control={
        <div className="flex min-w-0 gap-1">
          <Input
            aria-label="Profile name"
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
            Create
          </Button>
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label="Cancel creation"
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
