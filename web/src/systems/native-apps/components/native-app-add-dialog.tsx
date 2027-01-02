import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogHeader,
  SearchInput,
} from "@compozy/ui";
import { AppWindow } from "@compozy/ui/icons";

import { useNativeAppPicker } from "../hooks/use-native-app-picker";
import type { InstalledNativeApp, NativeAppGrant, NativeAppHolder } from "../types";
import { NativeAppHolderFields } from "./native-app-holder-fields";
import { NativeAppPickerList } from "./native-app-picker-list";

export interface NativeAppAddDialogProps {
  profile: string;
  /** The block that opened the dialog, or null for the button above the list. */
  initialHolder: NativeAppHolder | null;
  apps: readonly InstalledNativeApp[];
  grants: readonly NativeAppGrant[];
  onClose: () => void;
}

/** The installed apps for one agent. A refused app stays visible with its reason. */
export function NativeAppAddDialog({
  profile,
  initialHolder,
  apps,
  grants,
  onClose,
}: NativeAppAddDialogProps) {
  const locale = useLocale();
  const picker = useNativeAppPicker(profile, initialHolder, apps);
  const searchLabel = m.desktop_apps_search({}, { locale });
  return (
    <Dialog onOpenChange={open => !open && onClose()} open>
      <DialogContent
        className={`grid-rows-[auto_auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm", { fill: true })}`}
        data-testid="desktop-apps-add-dialog"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          icon={AppWindow}
          onClose={onClose}
          title={m.desktop_apps_add({}, { locale })}
        />
        <div className="flex flex-col gap-3 border-b border-line-soft px-5 py-4">
          <NativeAppHolderFields picker={picker} />
          <SearchInput
            aria-label={searchLabel}
            autoComplete="off"
            containerClassName="w-full min-w-0"
            onChange={picker.setQuery}
            placeholder={searchLabel}
            value={picker.query}
          />
        </div>
        <EntityDialogBody className="flex flex-col gap-4 py-2">
          <NativeAppPickerList
            grants={grants}
            installed={apps.length > 0}
            picker={picker}
            profile={profile}
          />
        </EntityDialogBody>
        <DialogFooter className="min-h-editor-footer items-center gap-3" variant="ruled">
          <p className="me-auto text-form-hint text-pretty text-muted-foreground max-[760px]:order-last">
            {m.desktop_apps_add_hint({}, { locale })}
          </p>
          <Button
            className="max-[760px]:min-h-button-cta-lg max-[760px]:w-full"
            onClick={onClose}
            type="button"
            variant="primary"
          >
            {m.desktop_apps_done({}, { locale })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
