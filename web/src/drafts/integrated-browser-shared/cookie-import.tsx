import { useState } from "react";
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  FormSection,
  Input,
  MetadataList,
  NativeSelect,
  Progress,
  Spinner,
} from "@compozy/ui";
import {
  ArrowLeft,
  ArrowRightLeft,
  Download,
  Globe,
  Lock,
  Monitor,
  ShieldCheck,
} from "@compozy/ui/icons";
import { workspace } from "@/systems/browser/mocks/browser-fixtures";
import { ModalSettingsFieldRow } from "@/systems/settings/components/settings-field-row";
import { SettingsEditorDialog } from "@/systems/settings/components/settings-editor-dialog";

const sources = [
  { name: "Chrome · Work", status: "ready" },
  { name: "Chrome · Personal", status: "ready" },
  { name: "Chromium · Default", status: "ready" },
  { name: "Edge · Default", status: "browser_running" },
  { name: "Brave · Default", status: "ready" },
  { name: "Vivaldi", status: "not_installed" },
  { name: "Opera", status: "not_installed" },
  { name: "Arc · Work", status: "ready" },
  { name: "Firefox · default-release", status: "ready" },
  { name: "Zen", status: "not_installed" },
  { name: "Safari · Personal", status: "needs_full_disk_access" },
] as const;
const availability = {
  ready: "Available",
  browser_running: "Close the browser first",
  needs_full_disk_access: "Full Disk Access required",
  unsupported_platform: "Unavailable on this system",
  not_installed: "Not installed",
};

const next: Record<string, string> = {
  discovering: "source",
  source: "consent",
  consent: "importing",
  importing: "summary",
  denied: "source",
};
const labels: Record<string, string> = {
  discovering: "Show sources",
  source: "Review import",
  consent: "Allow and import",
  importing: "Show result",
  summary: "Done",
  denied: "Try again",
};

function initialSelection(profiles: string[]): ImportSelection {
  return {
    source: sources[0].name,
    host: "northstar.example",
    computer: "This Mac",
    profile: "Work",
    target: profiles.includes("staging-admin") ? "staging-admin" : "default",
  };
}

function invalidHost(host: string) {
  return (
    !!host.trim() &&
    !/^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)*$/i.test(host.trim())
  );
}

export function CookieImport({
  initial,
  profiles,
  onClose,
}: {
  initial: string;
  profiles: string[];
  onClose: () => void;
}) {
  const [currentStep, setStep] = useState<string>();
  const step = currentStep ?? initial;
  const [selection, setSelection] = useState(() => initialSelection(profiles));
  const invalid = invalidHost(selection.host);
  return (
    <SettingsEditorDialog
      open
      mode="create"
      size="md"
      icon={Download}
      title="Import cookies"
      slug="browser-import"
      eyebrow="Browser profiles"
      description={
        step === "source"
          ? "Choose a profile on this Mac and a destination for its cookies."
          : undefined
      }
      isSaving={false}
      canSave={!invalid}
      saveLabel={labels[step]}
      onOpenChange={open => !open && onClose()}
      onSave={() => (step === "summary" ? onClose() : setStep(next[step] ?? "source"))}
      error={
        step === "denied"
          ? "Keychain denied access. Unlock your login keychain and allow access when macOS asks."
          : undefined
      }
    >
      {step === "source" ? (
        <ImportFields
          profiles={profiles}
          selection={selection}
          invalid={invalid}
          onChange={setSelection}
        />
      ) : (
        <ImportReview step={step} selection={selection} onBack={() => setStep("source")} />
      )}
    </SettingsEditorDialog>
  );
}

type ImportSelection = {
  source: string;
  host: string;
  computer: string;
  profile: string;
  target: string;
};

function ImportFields({
  profiles,
  selection,
  invalid,
  onChange,
}: {
  profiles: string[];
  selection: ImportSelection;
  invalid: boolean;
  onChange: (next: ImportSelection) => void;
}) {
  const { computer, profile, target, source, host } = selection;
  const remote = computer !== "This Mac";
  return (
    <div className="@container/import">
      <FormSection
        title="Source"
        icon={Globe}
        description="Safari requires Full Disk Access. Close the source browser if it holds a lock."
      >
        <div className="grid grid-cols-1 gap-4.5 @lg/import:grid-cols-2">
          <ModalSettingsFieldRow
            label="Browser and profile"
            control={
              <NativeSelect
                className="w-full min-w-0"
                value={source}
                onChange={event => onChange({ ...selection, source: event.target.value })}
              >
                {sources.map(item => (
                  <option key={item.name} value={item.name} disabled={item.status !== "ready"}>
                    {item.name}
                    {item.status === "ready" ? "" : " · " + availability[item.status]}
                  </option>
                ))}
              </NativeSelect>
            }
          />
          <ModalSettingsFieldRow
            label="Host filter"
            help="Leave empty to import all hosts."
            error={invalid ? "Enter a host without a scheme, path, or port." : undefined}
            control={
              <Input
                value={host}
                placeholder="example.com"
                onChange={event => onChange({ ...selection, host: event.target.value })}
              />
            }
          />
        </div>
      </FormSection>
      <FormSection
        title="Destination"
        icon={Monitor}
        description="Only persistent profiles can receive cookies."
      >
        <div className="grid grid-cols-1 gap-4.5 @lg/import:grid-cols-2">
          <ModalSettingsFieldRow
            label="Computer"
            control={
              <NativeSelect
                className="w-full min-w-0"
                value={computer}
                onChange={event => {
                  onChange({ ...selection, computer: event.target.value, target: "default" });
                }}
              >
                <option>This Mac</option>
                <option>Mac Studio</option>
              </NativeSelect>
            }
          />
          <ModalSettingsFieldRow
            label="Profile"
            control={
              <NativeSelect
                className="w-full min-w-0"
                value={profile}
                onChange={event => {
                  onChange({ ...selection, profile: event.target.value, target: "default" });
                }}
              >
                <option>Work</option>
                <option>Personal</option>
              </NativeSelect>
            }
          />
          <ModalSettingsFieldRow
            label="Workspace"
            control={
              <NativeSelect className="w-full min-w-0" value={workspace} disabled>
                <option>{workspace}</option>
              </NativeSelect>
            }
          />
          <ModalSettingsFieldRow
            label="Browser profile"
            control={
              <NativeSelect
                className="w-full min-w-0"
                value={target}
                onChange={event => onChange({ ...selection, target: event.target.value })}
              >
                {(remote || profile !== "Work" ? ["default", "customer-qa"] : profiles).map(
                  item => (
                    <option key={item}>{item}</option>
                  )
                )}
              </NativeSelect>
            }
          />
        </div>
      </FormSection>
    </div>
  );
}

function ImportReview({
  step,
  selection,
  onBack,
}: {
  step: string;
  selection: ImportSelection;
  onBack: () => void;
}) {
  const { computer, target, host } = selection;
  const remote = computer !== "This Mac";
  const result = step === "summary";
  const loading = step === "discovering" || step === "importing";
  const domain = host.trim() || "northstar.example";
  const skipped = ["assets." + domain, "auth." + domain];

  return (
    <div className="flex min-w-0 flex-col gap-4.5">
      {step !== "discovering" && (
        <ImportDetails selection={selection} onBack={step === "consent" ? onBack : undefined} />
      )}
      {loading && (
        <div role="status" className="flex flex-col gap-3 text-small-body">
          <div className="flex items-center gap-2">
            <Spinner />
            {step === "discovering"
              ? "Looking for browser profiles on this Mac…"
              : "Importing cookies into " + target + "…"}
          </div>
          {step === "importing" && <Progress aria-label="Importing cookies" value={62} />}
        </div>
      )}
      {step === "consent" && (
        <Alert variant="warning">
          <Lock />
          <AlertTitle>Allow access to these cookies?</AlertTitle>
          <AlertDescription>
            <p>
              Cookies can give the destination access to signed-in accounts. macOS may request
              Keychain access. Safari requires Full Disk Access.
            </p>
            {remote && (
              <p>
                The selected cookies will transfer to Mac Studio over an authenticated connection.
              </p>
            )}
            <p>
              This permission works once, for this selection only, and expires after 60 seconds.
            </p>
          </AlertDescription>
        </Alert>
      )}
      {result && (
        <Alert variant="success">
          <ShieldCheck />
          <AlertTitle>38 cookies imported · 3 skipped</AlertTitle>
          <AlertDescription>
            Skipped hosts
            <br />
            {skipped.join(", ")}
          </AlertDescription>
        </Alert>
      )}
    </div>
  );
}

function ImportDetails({ selection, onBack }: { selection: ImportSelection; onBack?: () => void }) {
  const { computer, profile, target, source, host } = selection;
  const destination = [computer, profile, workspace, target].join(" / ");
  return (
    <FormSection
      title="Import details"
      icon={ArrowRightLeft}
      rightLabel={
        onBack && (
          <Button size="sm" variant="ghost" onClick={onBack}>
            <ArrowLeft />
            Back
          </Button>
        )
      }
    >
      <MetadataList>
        <MetadataList.Row label="Source">{source}</MetadataList.Row>
        <MetadataList.Row label="Host filter">{host.trim() || "All hosts"}</MetadataList.Row>
        <MetadataList.Row label="Destination">{destination}</MetadataList.Row>
      </MetadataList>
    </FormSection>
  );
}
