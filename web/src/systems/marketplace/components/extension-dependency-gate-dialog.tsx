import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import type { ExtensionDependencyGate } from "./extension-dependency-model";
import { ExtensionTrustDialog } from "./extension-trust-dialog";

/**
 * The existing trust and gateway dialogs, titled with the dependency they gate. Dismissing either
 * cancels the whole Add before anything is installed.
 */
export function ExtensionDependencyGateDialog({
  gate,
  onAccept,
  onCancel,
}: {
  gate: ExtensionDependencyGate | null;
  onAccept: () => void;
  onCancel: () => void;
}) {
  const locale = useLocale();

  if (!gate) return null;
  const onOpenChange = (open: boolean) => {
    if (!open) onCancel();
  };
  return (
    <ExtensionTrustDialog
      action="install"
      description={m.marketplace_value_needs_name_which_isnt_verified_installing_it(
        { value: gate.requiredBy.join(", "), name: gate.name },
        { locale }
      )}
      key={`trust:${gate.name}`}
      name={gate.name}
      onConfirm={onAccept}
      onOpenChange={onOpenChange}
      open
    />
  );
}
