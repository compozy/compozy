import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { useLocale } from "@compozy/i18n/react";
import { alwaysOnDraft, alwaysOnPatch } from "../lib/always-on-settings";
import { alwaysOnFixture } from "../mocks/always-on-fixtures";
import { AlwaysOnSettingsView } from "./always-on-settings-view";

export const meta = definePrototype({
  title: "Always-on settings",
  route: "/settings/automation",
  surface: "Settings",
  states: [
    { id: "agents", label: "Agent limits" },
    { id: "limit", label: "Limit reached" },
    { id: "notifications", label: "Notifications" },
    { id: "off", label: "Push off" },
    { id: "inspection", label: "Inspection patterns" },
    { id: "invalid", label: "Invalid pattern" },
  ],
});

export default function AlwaysOnSettingsPrototype({ state }: PrototypeProps) {
  const locale = useLocale();
  const config = { ...alwaysOnFixture.config, push_enabled: state !== "off" };
  const panel =
    state === "invalid" || state === "inspection"
      ? "inspection"
      : state === "notifications" || state === "off"
        ? "notifications"
        : "agents";
  const draft = alwaysOnDraft(config, locale);
  const value =
    state === "invalid"
      ? { ...draft, patterns: [{ id: "invalid", value: "make -n file*" }] }
      : draft;
  return (
    <AlwaysOnSettingsView
      panel={panel}
      config={config}
      limitReached={state === "limit"}
      draft={value}
      errors={alwaysOnPatch(panel, value, locale).errors}
      onChange={() => undefined}
    />
  );
}
