import * as m from "@compozy/i18n/messages/profiles";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { Palette } from "@compozy/ui/icons";

import {
  Dialog,
  DialogContent,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  FieldError,
  type SymbolValue,
} from "@compozy/ui";

import { symbolOf } from "../lib/profile-identity";
import type { ProfileIconCatalogViewModel } from "../hooks/use-profile-icon-catalog";
import type { ProfilePayload, UpdateProfileParams } from "../types";
import { ProfileIdentityFields } from "./profile-identity-fields";

export interface ProfileIdentityDialogProps {
  catalog: ProfileIconCatalogViewModel;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  profile: ProfilePayload;
  isPending: boolean;
  error?: string | null;
  onSave: (patch: UpdateProfileParams) => void;
}

export function ProfileIdentityDialog({
  catalog,
  open,
  onOpenChange,
  profile,
  isPending,
  error = null,
  onSave,
}: ProfileIdentityDialogProps) {
  const locale = useLocale();
  const [color, setColor] = useState(profile.color);
  const [symbol, setSymbol] = useState<SymbolValue>(() => symbolOf(profile));
  const [colorValid, setColorValid] = useState(true);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className={`grid-rows-[auto_minmax(0,1fr)_auto] ${dialogShellClass("sm")}`}
        data-testid="profile-identity-dialog"
        showCloseButton={false}
        unframed
        onKeyDown={event => {
          // Frimousse handles arrow navigation at document level.
          if (event.key.startsWith("Arrow")) event.preventBaseUIHandler();
        }}
      >
        <EntityDialogHeader
          eyebrow={m.profiles_profiles({}, { locale })}
          icon={Palette}
          onClose={isPending ? undefined : () => onOpenChange(false)}
          title={m.profiles_edit({ name: profile.name }, { locale })}
        />
        <EntityDialogBody>
          <ProfileIdentityFields
            catalog={catalog}
            name={profile.name}
            color={color}
            onColorChange={setColor}
            onColorValidityChange={setColorValid}
            symbol={symbol}
            onSymbolChange={setSymbol}
            showName={false}
            testIdPrefix="profile-identity"
          />
          {error !== null ? <FieldError>{error}</FieldError> : null}
        </EntityDialogBody>
        <EntityDialogFooter
          cancelTestId="profile-identity-cancel"
          isSaving={isPending}
          onCancel={() => onOpenChange(false)}
          onPrimary={() => {
            if (!colorValid) return;
            onSave({
              color,
              ...(symbol.kind === "emoji" ? { emoji: symbol.value } : { icon: symbol.value }),
            });
          }}
          primaryDisabled={!colorValid}
          primaryLabel={m.profiles_save({}, { locale })}
          primaryTestId="profile-identity-confirm"
        />
      </DialogContent>
    </Dialog>
  );
}
