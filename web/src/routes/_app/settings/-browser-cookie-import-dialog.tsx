import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_routes";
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
  const locale = useLocale();

  const model = useBrowserCookieImport(props);
  const { review, busy, pending, label, advance, discovering, failed } = model;
  return (
    <SettingsEditorDialog
      open
      mode="create"
      size="md"
      icon={Download}
      title={m.web_routes_import_cookies({}, { locale })}
      slug="browser-import"
      eyebrow={m.web_routes_browser_profiles({}, { locale })}
      description={
        !review && !busy && !failed
          ? m.web_routes_choose_a_source_profile_and_a_destination_for({}, { locale })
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
  const locale = useLocale();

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
        title={m.web_routes_source({}, { locale })}
        icon={Globe}
        description={m.web_routes_safari_requires_full_disk_access_close_the_source({}, { locale })}
      >
        <div className="grid grid-cols-1 gap-4.5 @lg/import:grid-cols-2">
          <ModalSettingsFieldRow
            label={m.web_routes_browser_and_profile({}, { locale })}
            control={
              <Select
                value={source?.key ?? ""}
                onValueChange={next => next !== null && setSourceKey(next)}
              >
                <SelectTrigger aria-label={m.web_routes_browser_and_profile({}, { locale })}>
                  <SelectValue>
                    {source?.name ??
                      (retry
                        ? m.web_routes_no_available_profiles({}, { locale })
                        : m.web_routes_select_a_profile({}, { locale }))}
                  </SelectValue>
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="" disabled>
                    {retry
                      ? m.web_routes_no_available_profiles({}, { locale })
                      : m.web_routes_select_a_profile({}, { locale })}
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
            label={m.web_routes_host_filter({}, { locale })}
            help={m.web_routes_leave_empty_to_import_all_hosts({}, { locale })}
            error={
              invalid
                ? m.web_routes_enter_a_host_without_a_scheme_path_or({}, { locale })
                : undefined
            }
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
        title={m.web_routes_destination({}, { locale })}
        icon={Monitor}
        description={m.web_routes_only_persistent_profiles_can_receive_cookies({}, { locale })}
      >
        <div className="grid grid-cols-1 gap-4.5 @lg/import:grid-cols-2">
          <ModalSettingsFieldRow
            label={m.web_routes_computer({}, { locale })}
            control={<span className="truncate text-small-body">{computer}</span>}
          />
          <ModalSettingsFieldRow
            label={m.web_routes_profile({}, { locale })}
            control={<span className="truncate text-small-body">{scope.profile}</span>}
          />
          <ModalSettingsFieldRow
            label={m.web_routes_workspace({}, { locale })}
            control={<span className="truncate text-small-body">{workspaceName}</span>}
          />
          <ModalSettingsFieldRow
            label={m.web_routes_browser_profile({}, { locale })}
            control={
              <Select
                value={target?.id ?? ""}
                onValueChange={next => next !== null && setTargetId(next)}
              >
                <SelectTrigger aria-label={m.web_routes_browser_profile({}, { locale })}>
                  <SelectValue>
                    {target?.name ?? m.web_routes_choose_a_destination({}, { locale })}
                  </SelectValue>
                </SelectTrigger>
                <SelectContent>
                  {!target && (
                    <SelectItem value="" disabled>
                      {m.web_routes_choose_a_destination({}, { locale })}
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
  const locale = useLocale();

  const { review, consent, back, computer, busy, discovering, expired, remote, result } = model;
  return (
    <div className="flex min-w-0 flex-col gap-4.5">
      {review && (
        <FormSection
          title={m.web_routes_import_details({}, { locale })}
          icon={ArrowRightLeft}
          rightLabel={
            consent && (
              <Button size="sm" variant="ghost" onClick={back}>
                <ArrowLeft />
                {m.web_routes_back({}, { locale })}
              </Button>
            )
          }
        >
          <MetadataList>
            <MetadataList.Row label={m.web_routes_source({}, { locale })}>
              {review.sourceName}
            </MetadataList.Row>
            <MetadataList.Row label={m.web_routes_host_filter({}, { locale })}>
              {review.request.host_filter || m.web_routes_all_hosts({}, { locale })}
            </MetadataList.Row>
            <MetadataList.Row label={m.web_routes_destination({}, { locale })}>
              {[computer, scope.profile, workspaceName, review.target.name].join(" / ")}
            </MetadataList.Row>
          </MetadataList>
        </FormSection>
      )}
      {busy && (
        <div role="status" className="flex items-center gap-2 text-small-body">
          <Spinner />
          {discovering
            ? m.web_routes_looking_for_browser_profiles({}, { locale })
            : m.web_routes_importing_cookies_into_name(
                { name: review?.target.name ?? "" },
                { locale }
              )}
        </div>
      )}
      {consent && !expired && (
        <Alert variant="warning">
          <Lock />
          <AlertTitle>{m.web_routes_allow_access_to_these_cookies({}, { locale })}</AlertTitle>
          <AlertDescription>
            <p>{m.web_routes_cookies_can_give_the_destination_access_to_signed({}, { locale })}</p>
            {remote && <p>{m.web_routes_the_import_runs_on_computer({ computer }, { locale })}</p>}
            <p>{m.web_routes_this_permission_works_once_for_this_selection_only({}, { locale })}</p>
          </AlertDescription>
        </Alert>
      )}
      {result && (
        <Alert variant="success">
          <ShieldCheck />
          <AlertTitle>
            {m.web_routes_imported_cookies_imported_skipped_skipped(
              { imported: result.imported_count, skipped: result.skipped_count },
              { locale }
            )}
          </AlertTitle>
          {!!result.skipped_hosts?.length && (
            <AlertDescription>
              {m.web_routes_skipped_hosts({}, { locale })}
              <br />
              {result.skipped_hosts.join(", ")}
            </AlertDescription>
          )}
        </Alert>
      )}
    </div>
  );
}
