import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { Download, Upload } from "@compozy/ui/icons";
import { useRef, type ReactNode } from "react";

import { Button } from "@compozy/ui";

import { windowManagerApplyMessage, type WindowManagerConfig } from "@/systems/os";
import {
  LayoutProfileGrid,
  LayoutStage,
  SettingsGroup,
  SettingsPageFrame,
  SettingsPageState,
  SettingsSaveBar,
  useLayoutsSettingsData,
  useSettingsSaveBarState,
  useSettingsTopbar,
  useWindowManagerConfigEditor,
  useWindowManagerLayoutEditor,
  useWindowManagerLayoutProfiles,
  WindowManagerConfigEditor,
  type WindowManagerLayoutResourceRecord,
  type WindowManagerLayoutState,
} from "@/systems/settings";

/**
 * The workspace layout and the layouts saved from it. Both read one draft, so a
 * saved layout captures exactly what is on the canvas, and loading one asks
 * before it discards unapplied edits.
 */
function LayoutSections({
  initial,
  profileName,
  profiles,
  workspaceId,
}: {
  initial: WindowManagerLayoutState;
  profileName: string;
  profiles: readonly WindowManagerLayoutResourceRecord[];
  workspaceId: string;
}) {
  const locale = useLocale();

  const fileInput = useRef<HTMLInputElement>(null);
  const editor = useWindowManagerLayoutEditor(workspaceId, profileName, initial);
  const savedLayouts = useWindowManagerLayoutProfiles({
    workspaceId,
    profileId: profileName,
    document: editor.draft,
    profiles,
    draftDirty: editor.dirty,
    onLoad: source => void editor.loadSource(source),
  });

  const exportDocument = () => {
    const blob = new Blob([JSON.stringify(editor.exportDocument(), null, 2)], {
      type: "application/json",
    });
    const url = URL.createObjectURL(blob);
    const anchor = window.document.createElement("a");
    anchor.href = url;
    anchor.download = `layout-${workspaceId}.json`;
    window.document.body.append(anchor);
    anchor.click();
    anchor.remove();
    URL.revokeObjectURL(url);
  };

  return (
    <>
      <SettingsGroup
        action={
          <>
            <input
              accept="application/json,.json"
              className="hidden"
              data-testid="layout-import-input"
              ref={fileInput}
              type="file"
              onChange={event => {
                const file = event.target.files?.[0];
                event.target.value = "";
                if (file) void editor.importDocument(file);
              }}
            />
            <Button
              data-testid="layout-import"
              size="sm"
              type="button"
              variant="secondary"
              onClick={() => fileInput.current?.click()}
            >
              <Upload aria-hidden="true" className="size-3.5" />
              {m.web_routes_import_layout_file({}, { locale })}
            </Button>
            <Button
              data-testid="layout-export"
              size="sm"
              type="button"
              variant="secondary"
              onClick={exportDocument}
            >
              <Download aria-hidden="true" className="size-3.5" />
              {m.web_routes_export_layout_file({}, { locale })}
            </Button>
          </>
        }
        bare
        help={m.web_routes_pick_a_desktop_and_a_tab_then_rearrange({}, { locale })}
        description={m.web_routes_compozyos_checks_the_result_before_anything_is_applied(
          {},
          { locale }
        )}
        title={m.web_routes_project_layout({}, { locale })}
      >
        <LayoutStage editor={editor} />
      </SettingsGroup>

      <SettingsGroup
        bare
        help={m.web_routes_load_one_into_the_editor_then_review_and({}, { locale })}
        title={m.web_routes_saved_layouts({}, { locale })}
      >
        <LayoutProfileGrid document={editor.draft} editor={savedLayouts} />
      </SettingsGroup>
    </>
  );
}

/**
 * The loaded page. Split from the route component so the config editor's hooks
 * sit above the frame — the one floating save bar on this page belongs to the
 * global config, and the layout document reviews inside its own card.
 */
function LayoutsSettingsView({
  config,
  revision,
  refetchConfigRevision,
  layout,
  meta,
  profileName,
  profiles,
  workspaceId,
}: {
  config: WindowManagerConfig;
  revision?: string;
  refetchConfigRevision?: () => Promise<string | undefined>;
  layout: WindowManagerLayoutState | null;
  meta: ReadonlyArray<{ key: string; content: ReactNode }>;
  profileName: string;
  profiles: readonly WindowManagerLayoutResourceRecord[];
  workspaceId: string;
}) {
  const locale = useLocale();

  const configEditor = useWindowManagerConfigEditor(config, revision, refetchConfigRevision);
  const saveBarState = useSettingsSaveBarState({
    isDirty: configEditor.dirty || configEditor.error !== null,
    isInvalid: configEditor.problems.length > 0,
    isSaving: configEditor.phase === "saving",
    isConflict: configEditor.isConflict,
    error: configEditor.error instanceof Error ? configEditor.error.message : null,
    warnings: [
      ...configEditor.problems.map(problem => problem.message),
      ...(configEditor.result?.apply.warnings ?? []),
      ...(configEditor.result &&
      (configEditor.result.apply.next_action !== "none" ||
        (!configEditor.result.apply.applied && !configEditor.result.apply.skipped))
        ? [windowManagerApplyMessage(configEditor.result.apply, locale)]
        : []),
    ],
    lastAppliedLabel: configEditor.result
      ? windowManagerApplyMessage(configEditor.result.apply, locale)
      : null,
  });

  return (
    <SettingsPageFrame
      description={m.web_routes_the_layout_applies_from_its_own_apply_button({}, { locale })}
      meta={meta}
      saveBar={
        <SettingsSaveBar
          slug="layouts"
          state={saveBarState}
          onReload={configEditor.reloadLatest}
          onReapply={configEditor.reapply}
          onReset={configEditor.reset}
          onSave={configEditor.save}
        />
      }
      slug="layouts"
      width="canvas"
    >
      {workspaceId === "" || layout === null ? (
        <SettingsGroup title={m.web_routes_project_layout({}, { locale })}>
          <p className="px-4 py-5 text-form-label text-subtle">
            {m.web_routes_open_a_project_to_see_and_change_its({}, { locale })}
          </p>
        </SettingsGroup>
      ) : (
        <LayoutSections
          initial={layout}
          key={`${workspaceId}:${profileName}`}
          profileName={profileName}
          profiles={profiles}
          workspaceId={workspaceId}
        />
      )}
      <WindowManagerConfigEditor editor={configEditor} />
    </SettingsPageFrame>
  );
}

/** Global window-manager defaults plus the active workspace's authoritative layout. */
export function LayoutsSettingsPage() {
  const locale = useLocale();

  useSettingsTopbar();
  const data = useLayoutsSettingsData();

  if (data.isPending) return <SettingsPageState slug="layouts" state="loading" />;
  if (data.error !== null) {
    return (
      <SettingsPageState error={data.error} onRetry={data.retry} slug="layouts" state="error" />
    );
  }
  if (data.config === null) return <SettingsPageState slug="layouts" state="loading" />;

  const meta = [
    data.workspaceName ? { key: "workspace", content: <span>{data.workspaceName}</span> } : null,
    {
      key: "profiles",
      content: (
        <span>
          {(data.profiles.length === 1
            ? m.web_routes_saved_layout_one
            : m.web_routes_saved_layout_many)(
            { count: data.profiles.length.toLocaleString(locale) },
            { locale }
          )}
        </span>
      ),
    },
  ].filter((entry): entry is NonNullable<typeof entry> => entry !== null);

  return (
    <LayoutsSettingsView
      config={data.config}
      revision={data.revision}
      refetchConfigRevision={data.refetchConfigRevision}
      layout={data.layout}
      meta={meta}
      profileName={data.profileName}
      profiles={data.profiles}
      workspaceId={data.workspaceId}
    />
  );
}
