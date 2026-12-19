import { useState } from "react";
import {
  Alert,
  AlertDescription,
  Button,
  ConfirmDialog,
  Input,
  NativeSelect,
  Pill,
} from "@compozy/ui";
import {
  AlertTriangle,
  Download,
  Eraser,
  Globe,
  KeyRound,
  Link2,
  Lock,
  Plus,
  ShieldCheck,
  Trash2,
  UserRound,
  Users,
  X,
} from "@compozy/ui/icons";
import { origin, secretRef, workspace } from "@/systems/browser/mocks/browser-fixtures";
import { SettingRow } from "@/systems/settings/components/setting-row";
import { SettingsGroup } from "@/systems/settings/components/settings-group";
import { CookieImport } from "./cookie-import";
import { visit, type Scene } from "./navigation";
import { BrowserSettingLabel } from "./settings-label";

const importSteps = ["discovering", "source", "consent", "importing", "summary", "denied"];

const examples = ["staging-admin", "customer-qa"];

function ProfileName({
  name,
  limit,
  persistent,
  setName,
  onCreate,
}: {
  name: string;
  limit: boolean;
  persistent: string[];
  setName: (name: string | null) => void;
  onCreate: (name: string) => void;
}) {
  const valid = /^[a-z0-9][a-z0-9-]*$/.test(name) && ![...persistent, "incognito"].includes(name);
  return (
    <SettingRow
      label={<BrowserSettingLabel icon={UserRound}>Profile name</BrowserSettingLabel>}
      description="Use lowercase letters, numbers and hyphens."
      error={name && !valid ? "Choose a unique name in this format." : undefined}
      control={
        <div className="flex gap-1">
          <Input
            value={name}
            placeholder="checkout-qa"
            onChange={event => setName(event.target.value)}
          />
          <Button size="sm" disabled={!valid || limit} onClick={() => onCreate(name)}>
            Create
          </Button>
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label="Cancel creation"
            onClick={() => setName(null)}
          >
            <X />
          </Button>
        </div>
      }
    />
  );
}

function ProfileRow({
  profile,
  cleared,
  viewer,
  onAction,
}: {
  profile: string;
  cleared: boolean;
  viewer: boolean;
  onAction: (action: "clear" | "delete") => void;
}) {
  return (
    <SettingRow
      label={<BrowserSettingLabel icon={UserRound}>{profile}</BrowserSettingLabel>}
      description={
        cleared
          ? "Cookies and cache cleared"
          : profile === "default"
            ? "Default for new tabs"
            : "Persistent"
      }
      control={
        !viewer && (
          <div className="flex items-center gap-1">
            <Button size="sm" variant="ghost" onClick={() => onAction("clear")}>
              <Eraser />
              Clear cookies and cache
            </Button>
            {profile !== "default" && (
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label={"Delete " + profile}
                onClick={() => onAction("delete")}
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
  action,
  selected,
  close,
  onConfirm,
}: {
  action: string;
  selected: string;
  close: () => void;
  onConfirm: () => void;
}) {
  const remove = action === "delete";
  return (
    <ConfirmDialog
      open={remove || action === "clear"}
      title={remove ? "Delete " + selected + "?" : "Clear cookies and cache for " + selected + "?"}
      description={
        remove
          ? "Browser deletes this profile and all of its site data. You cannot undo this action."
          : "This signs you out of sites in this browser profile. Other profiles keep their data."
      }
      tone="destructive"
      confirmIcon={remove ? Trash2 : Eraser}
      confirmLabel={remove ? "Delete profile" : "Clear cookies and cache"}
      cancelLabel="Cancel"
      onOpenChange={open => !open && close()}
      onConfirm={onConfirm}
    />
  );
}

function CookieImportRow({ disabled, onImport }: { disabled: boolean; onImport: () => void }) {
  return (
    <SettingRow
      label={<BrowserSettingLabel icon={Globe}>Import cookies</BrowserSettingLabel>}
      description={
        disabled
          ? "The daemon has disabled cookie import."
          : "Use a browser profile on this computer."
      }
      control={
        <Button variant="secondary" size="sm" disabled={disabled} onClick={onImport}>
          <Download />
          Import cookies from another browser…
        </Button>
      }
    />
  );
}

export function Profiles({ state, viewer }: Scene) {
  const [profiles, setProfiles] = useState(
    state === "limit"
      ? [...examples, ...Array.from({ length: 22 }, (_, i) => "release-" + (i + 1))]
      : examples
  );
  const [cleared, setCleared] = useState(() => new Set<string>());
  const [draft, setName] = useState<string | null>(null);
  const creating = draft !== null;
  const [selected, setSelected] = useState("staging-admin");
  const [action, setAction] = useState(viewer ? "" : state);
  const limit = profiles.length >= 24;
  const persistent = ["default", ...profiles];

  const close = () => setAction("");
  return (
    <SettingsGroup
      title={<BrowserSettingLabel icon={Users}>Browser profiles</BrowserSettingLabel>}
      description={
        limit
          ? "This workspace has 24 named profiles. Delete one to create another."
          : "Each persistent profile keeps its own cookies and site data."
      }
      action={
        !viewer && (
          <Button
            size="sm"
            variant="secondary"
            disabled={limit || creating}
            onClick={() => setName("")}
          >
            <Plus />
            Create profile
          </Button>
        )
      }
    >
      {creating && (
        <ProfileName
          name={draft}
          limit={limit}
          persistent={persistent}
          setName={setName}
          onCreate={name => {
            setProfiles([...profiles, name]);
            setName(null);
          }}
        />
      )}
      {!viewer && (
        <CookieImportRow
          disabled={state === "disabled"}
          onImport={() => setAction("discovering")}
        />
      )}
      {persistent.map(profile => (
        <ProfileRow
          key={profile}
          profile={profile}
          cleared={cleared.has(profile)}
          viewer={viewer}
          onAction={choice => {
            setSelected(profile);
            setAction(choice);
          }}
        />
      ))}
      <SettingRow
        label={<BrowserSettingLabel icon={Lock}>Incognito</BrowserSettingLabel>}
        description="Browser discards site data when the last tab closes."
        control={<Pill size="xs">Temporary</Pill>}
      />
      <ProfileConfirmation
        action={action}
        selected={selected}
        close={close}
        onConfirm={() => {
          if (action === "delete") setProfiles(profiles.filter(item => item !== selected));
          else setCleared(new Set(cleared).add(selected));
          close();
        }}
      />
      {importSteps.includes(action) && (
        <CookieImport initial={action} profiles={persistent} onClose={close} />
      )}
    </SettingsGroup>
  );
}

const reader = "vault:browser/checkout-reader";
function validOrigin(text: string) {
  try {
    const url = new URL(text);
    return url.origin === text && ["https:", "http:"].includes(url.protocol);
  } catch {
    return false;
  }
}

export function OriginPolicies({ state, viewer }: Scene) {
  const [policies, setPolicies] = useState<Record<string, string[]>>({
    [secretRef]: state === "policy" ? [] : [origin],
    [reader]: [],
  });
  const [ref, setRef] = useState(secretRef);
  const [address, setAddress] = useState(state === "policy" ? origin : "");
  const allowed = policies[ref] ?? [];
  const valid = validOrigin(address) && !allowed.includes(address);
  return (
    <SettingsGroup
      title={<BrowserSettingLabel icon={ShieldCheck}>Vault origin policies</BrowserSettingLabel>}
      description={"Work / " + workspace}
      action={
        !viewer && (
          <Button variant="secondary" size="sm" onClick={() => visit("vault", "create")}>
            <KeyRound />
            New browser secret
          </Button>
        )
      }
    >
      <SettingRow
        label={<BrowserSettingLabel icon={KeyRound}>Secret</BrowserSettingLabel>}
        control={
          <NativeSelect
            value={ref}
            onChange={event => {
              setRef(event.target.value);
              setAddress("");
            }}
          >
            {Object.keys(policies).map(item => (
              <option key={item}>{item}</option>
            ))}
          </NativeSelect>
        }
      />
      {!allowed.length && (
        <div className="px-4 py-2">
          <Alert variant="warning">
            <AlertTriangle />
            <AlertDescription>
              Browser cannot fill this secret until an operator approves an exact origin.
            </AlertDescription>
          </Alert>
        </div>
      )}
      {allowed.map(item => (
        <SettingRow
          key={item}
          label={<BrowserSettingLabel icon={Globe}>{item}</BrowserSettingLabel>}
          description="Approved origin"
          control={
            !viewer && (
              <Button
                variant="ghost"
                size="sm"
                onClick={() =>
                  setPolicies({ ...policies, [ref]: allowed.filter(saved => saved !== item) })
                }
              >
                <X />
                Remove
              </Button>
            )
          }
        />
      ))}
      {!viewer && (
        <SettingRow
          label={<BrowserSettingLabel icon={Link2}>Allow an origin</BrowserSettingLabel>}
          description="Include the scheme, host and port. Omit the path."
          error={
            address && !valid ? "Enter a new exact origin without a path or wildcard." : undefined
          }
          control={
            <div className="flex flex-wrap items-center gap-2">
              <Input
                className="w-64"
                value={address}
                placeholder="https://staging.example.com"
                onChange={event => setAddress(event.target.value.trim())}
              />
              <Button
                size="sm"
                disabled={!valid}
                onClick={() => {
                  setPolicies({ ...policies, [ref]: [...allowed, address] });
                  setAddress("");
                }}
              >
                <ShieldCheck />
                Approve origin
              </Button>
            </div>
          }
        />
      )}
    </SettingsGroup>
  );
}
