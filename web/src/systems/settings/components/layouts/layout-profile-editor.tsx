import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_layout";
import { useLocale } from "@compozy/i18n/react";
import { Button, Field, FieldDescription, FieldLabel, Input, PillGroup, cn } from "@compozy/ui";

import type { WindowManagerLayoutProfilesModel } from "../../hooks/use-window-manager-layout-profiles";
import type {
  WindowManagerLayoutAspect,
  WindowManagerLayoutDocument,
  WindowManagerLayoutOverflow,
  WindowManagerLayoutScopeKind,
} from "../../lib/window-manager-layout-types";

interface LayoutProfileEditorProps {
  editor: WindowManagerLayoutProfilesModel;
  document: WindowManagerLayoutDocument;
  onClose: () => void;
}

const SCOPES = (
  locale: Locale
): ReadonlyArray<{ value: WindowManagerLayoutScopeKind; label: string; hint: string }> => [
  {
    value: "workspace",
    get label() {
      return m.settings_layout_this_project({}, { locale });
    },
    get hint() {
      return m.settings_layout_visible_only_inside_this_project({}, { locale });
    },
  },
  {
    value: "user",
    get label() {
      return m.settings_layout_every_project({}, { locale });
    },
    get hint() {
      return m.settings_layout_available_in_every_project_on_this_machine({}, { locale });
    },
  },
];

const ASPECTS = (
  locale: Locale
): ReadonlyArray<{ value: WindowManagerLayoutAspect; label: string }> => [
  {
    value: "any",
    get label() {
      return m.settings_layout_any({}, { locale });
    },
  },
  {
    value: "landscape",
    get label() {
      return m.settings_layout_landscape({}, { locale });
    },
  },
  {
    value: "portrait",
    get label() {
      return m.settings_layout_portrait({}, { locale });
    },
  },
];

const OVERFLOWS = (
  locale: Locale
): ReadonlyArray<{
  value: WindowManagerLayoutOverflow;
  label: string;
  hint: string;
}> => [
  {
    value: "stack",
    get label() {
      return m.settings_layout_open_as_tabs({}, { locale });
    },
    get hint() {
      return m.settings_layout_windows_that_no_longer_fit_open_as_tabs({}, { locale });
    },
  },
  {
    value: "reject",
    get label() {
      return m.settings_layout_refuse_to_restore({}, { locale });
    },
    get hint() {
      return m.settings_layout_the_layout_is_not_applied_at_all({}, { locale });
    },
  },
];

/** The five fields a `window_layout` resource actually stores, and nothing else. */
export function LayoutProfileEditor({ editor, document, onClose }: LayoutProfileEditorProps) {
  const locale = useLocale();

  const slots = Object.keys(document.windows).length;
  const forking = editor.selected !== null && editor.selected.id !== editor.id.trim();
  const scopeHint = SCOPES(locale).find(scope => scope.value === editor.scope)?.hint;

  return (
    <div
      className="@container/profile flex flex-col overflow-hidden rounded-lg bg-card shadow-card"
      data-testid="layout-profile-editor"
    >
      <div className="grid gap-3.5 p-4 @lg/profile:grid-cols-2">
        <ProfileField htmlFor="layout-profile-name" label={m.settings_layout_name({}, { locale })}>
          <Input
            id="layout-profile-name"
            placeholder={m.settings_layout_two_up_review({}, { locale })}
            value={editor.displayName}
            onChange={event => editor.setDisplayName(event.target.value)}
          />
        </ProfileField>
        <ProfileField
          hint={
            forking
              ? m.settings_layout_changing_the_id_saves_a_new_layout_instead({}, { locale })
              : m.settings_layout_unique_among_these_layouts_a_project_layout_replaces(
                  {},
                  { locale }
                )
          }
          htmlFor="layout-profile-id"
          label={m.settings_layout_resource_id({}, { locale })}
        >
          <Input
            className="font-mono"
            id="layout-profile-id"
            placeholder="two-up-review"
            value={editor.id}
            onChange={event => editor.setId(event.target.value)}
          />
        </ProfileField>
        <ProfileField hint={scopeHint} label={m.settings_layout_who_can_use_it({}, { locale })}>
          <PillGroup
            aria-label={m.settings_layout_who_can_use_it({}, { locale })}
            items={SCOPES(locale)}
            value={editor.scope}
            onChange={editor.setScope}
            size="sm"
          />
        </ProfileField>
        <ProfileField
          hint={m.settings_layout_stored_on_the_layout_nothing_selects_a_layout({}, { locale })}
          label={m.settings_layout_screen_shape({}, { locale })}
        >
          <PillGroup
            aria-label={m.settings_layout_screen_shape({}, { locale })}
            items={ASPECTS(locale)}
            value={editor.aspect}
            onChange={editor.setAspect}
            size="sm"
          />
        </ProfileField>
        <ProfileField
          className="@lg/profile:col-span-2"
          label={m.settings_layout_when_there_is_not_enough_room({}, { locale })}
        >
          <PillGroup
            aria-label={m.settings_layout_when_there_is_not_enough_room({}, { locale })}
            items={OVERFLOWS(locale)}
            value={editor.overflow}
            onChange={editor.setOverflow}
            size="sm"
          />
        </ProfileField>
      </div>
      <div className="flex flex-wrap items-center gap-2 border-t border-line-soft px-4 py-2.5">
        <span className="flex-1 text-form-hint text-subtle">
          {(slots === 1 ? m.settings_layout_captured_one : m.settings_layout_captured_many)(
            { count: slots.toLocaleString(locale) },
            { locale }
          )}
        </span>
        {editor.error ? (
          <span className="text-form-hint text-destructive" role="alert">
            {editor.error.message}
          </span>
        ) : null}
        <Button size="sm" type="button" variant="ghost" onClick={onClose}>
          {m.settings_layout_cancel({}, { locale })}
        </Button>
        <Button
          data-testid="layout-profile-save"
          disabled={
            editor.id.trim() === "" || editor.displayName.trim() === "" || editor.phase === "saving"
          }
          size="sm"
          type="button"
          onClick={editor.saveProfile}
        >
          {editor.phase === "saving"
            ? m.settings_layout_saving({}, { locale })
            : m.settings_layout_save_layout({}, { locale })}
        </Button>
      </div>
    </div>
  );
}

function ProfileField({
  label,
  hint,
  htmlFor,
  className,
  children,
}: {
  label: string;
  hint?: string;
  htmlFor?: string;
  className?: string;
  children: React.ReactNode;
}) {
  return (
    <Field className={cn("min-w-0 gap-1.5", className)}>
      <FieldLabel className="text-form-label font-medium text-fg" htmlFor={htmlFor}>
        {label}
      </FieldLabel>
      {children}
      {hint ? <FieldDescription className="text-form-hint">{hint}</FieldDescription> : null}
    </Field>
  );
}
