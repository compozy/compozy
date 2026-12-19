import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  FormSection,
  Input,
  MetadataList,
  Select,
  SelectTrigger,
  SelectValue,
  SelectContent,
  SelectItem,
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
import { ModalSettingsFieldRow } from "@/systems/settings/components/settings-field-row";
import { SettingsEditorDialog } from "@/systems/settings/components/settings-editor-dialog";
import {
  useBrowserCookieImport,
  type ImportProps,
} from "./-browser/hooks/use-browser-cookie-import";

export function BrowserCookieImportDialog(props: ImportProps) {
  const model = useBrowserCookieImport(props);
  const { review, busy, pending, label, advance, discovering, failed } = model;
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
        !review && !busy && !failed
          ? "Choose a source profile and a destination for its cookies."
          : undefined
      }
      isSaving={pending}
      canSave={model.canSave}
      saveLabel={label}
      onOpenChange={open => {
        if (!open && !pending) props.onClose();
      }}
      onSave={advance}
      error={model.error}
    >
      {!review && !discovering && !failed ? (
        <ImportFields
          model={model}
          profiles={props.profiles}
          scope={props.scope}
          workspaceName={props.workspaceName}
        />
      ) : (
        <ImportReview model={model} scope={props.scope} workspaceName={props.workspaceName} />
      )}
    </SettingsEditorDialog>
  );
}

type ImportViewProps = Pick<ImportProps, "scope" | "workspaceName"> & {
  model: ReturnType<typeof useBrowserCookieImport>;
};

function ImportFields({
  model,
  profiles,
  scope,
  workspaceName,
}: ImportViewProps & Pick<ImportProps, "profiles">) {
  const {
    choices,
    source,
    target,
    filter,
    setSourceKey,
    setTargetId,
    setFilter,
    invalid,
    retry,
    computer,
  } = model;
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
              <Select
                value={source?.key ?? ""}
                onValueChange={next => next !== null && setSourceKey(next)}
              >
                <SelectTrigger aria-label="Browser and profile">
                  <SelectValue>
                    {source?.name ?? (retry ? "No available profiles" : "Select a profile")}
                  </SelectValue>
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="" disabled>
                    {retry ? "No available profiles" : "Select a profile"}
                  </SelectItem>
                  {choices.map(item => (
                    <SelectItem key={item.key} value={item.key} disabled={item.disabled}>
                      {item.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            }
          />
          <ModalSettingsFieldRow
            label="Host filter"
            help="Leave empty to import all hosts."
            error={invalid ? "Enter a host without a scheme, path, or port." : undefined}
            control={
              <Input
                value={filter}
                placeholder="example.com"
                onChange={event => setFilter(event.target.value)}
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
            control={<span className="truncate text-small-body">{computer}</span>}
          />
          <ModalSettingsFieldRow
            label="Profile"
            control={<span className="truncate text-small-body">{scope.profile}</span>}
          />
          <ModalSettingsFieldRow
            label="Workspace"
            control={<span className="truncate text-small-body">{workspaceName}</span>}
          />
          <ModalSettingsFieldRow
            label="Browser profile"
            control={
              <Select
                value={target?.id ?? ""}
                onValueChange={next => next !== null && setTargetId(next)}
              >
                <SelectTrigger aria-label="Browser profile">
                  <SelectValue>{target?.name ?? "Choose a destination"}</SelectValue>
                </SelectTrigger>
                <SelectContent>
                  {!target && (
                    <SelectItem value="" disabled>
                      Choose a destination
                    </SelectItem>
                  )}
                  {profiles.map(item => (
                    <SelectItem key={item.id} value={item.id}>
                      {item.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            }
          />
        </div>
      </FormSection>
    </div>
  );
}

function ImportReview({ model, scope, workspaceName }: ImportViewProps) {
  const { review, consent, back, computer, busy, discovering, expired, remote, result } = model;
  return (
    <div className="flex min-w-0 flex-col gap-4.5">
      {review && (
        <FormSection
          title="Import details"
          icon={ArrowRightLeft}
          rightLabel={
            consent && (
              <Button size="sm" variant="ghost" onClick={back}>
                <ArrowLeft />
                Back
              </Button>
            )
          }
        >
          <MetadataList>
            <MetadataList.Row label="Source">{review.sourceName}</MetadataList.Row>
            <MetadataList.Row label="Host filter">
              {review.request.host_filter || "All hosts"}
            </MetadataList.Row>
            <MetadataList.Row label="Destination">
              {[computer, scope.profile, workspaceName, review.target.name].join(" / ")}
            </MetadataList.Row>
          </MetadataList>
        </FormSection>
      )}
      {busy && (
        <div role="status" className="flex items-center gap-2 text-small-body">
          <Spinner />
          {discovering
            ? "Looking for browser profiles…"
            : "Importing cookies into " + review?.target.name + "…"}
        </div>
      )}
      {consent && !expired && (
        <Alert variant="warning">
          <Lock />
          <AlertTitle>Allow access to these cookies?</AlertTitle>
          <AlertDescription>
            <p>
              Cookies can give the destination access to signed-in accounts. macOS may request
              Keychain access. Safari requires Full Disk Access.
            </p>
            {remote && <p>The import runs on {computer}.</p>}
            <p>
              This permission works once, for this selection only, and expires after 60 seconds.
            </p>
          </AlertDescription>
        </Alert>
      )}
      {result && (
        <Alert variant="success">
          <ShieldCheck />
          <AlertTitle>
            {result.imported_count} cookies imported · {result.skipped_count} skipped
          </AlertTitle>
          {!!result.skipped_hosts?.length && (
            <AlertDescription>
              Skipped hosts
              <br />
              {result.skipped_hosts.join(", ")}
            </AlertDescription>
          )}
        </Alert>
      )}
    </div>
  );
}
