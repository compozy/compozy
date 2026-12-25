import { RuntimeSelector, type RuntimeSelectorValue } from "@/systems/runtime";
import { useSettingsRuntimeCatalog } from "@/systems/settings";

import type { PanelBlock } from "../../types";
import { FormBlockView, type FormRuntimeFieldProps } from "./form-block-view";

function RuntimeField({ id, value, disabled, onChange }: FormRuntimeFieldProps) {
  const catalog = useSettingsRuntimeCatalog();
  const current: RuntimeSelectorValue =
    value && typeof value === "object"
      ? {
          provider: "",
          model: "",
          reasoning_effort: "",
          ...(value as Partial<RuntimeSelectorValue>),
        }
      : { provider: "", model: "", reasoning_effort: "" };
  return (
    <RuntimeSelector
      disabled={disabled}
      loading={catalog.loading}
      models={catalog.models}
      onChange={onChange}
      providers={catalog.providers}
      triggerId={id}
      value={current}
    />
  );
}

/** `form` with the model catalog of the settings in its `runtime` field. */
export function FormBlock({ block }: { block: PanelBlock }) {
  return <FormBlockView block={block} runtimeField={RuntimeField} />;
}
