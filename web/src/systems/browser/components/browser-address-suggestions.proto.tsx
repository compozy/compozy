import { Command, Surface } from "@compozy/ui";
import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { addressProblemMessage } from "../lib/browser-address";
import { addressSuggestions } from "../lib/browser-address-suggestions";
import { addressFixtures, fixtureAction } from "../mocks/browser-window-fixtures";
import { BrowserAddressError, BrowserAddressSuggestions } from "./browser-address-suggestions";

export const meta = definePrototype({
  title: "Address panel",
  spec: "browser-ux",
  surface: "S5",
  route: "/browser/brw_checkout",
  states: [
    { id: "matches", label: "The search, then tabs, servers and visits" },
    { id: "host", label: "A visited host that starts with the text" },
    { id: "address", label: "A typed address" },
    { id: "search", label: "Search only" },
    { id: "error", label: "The address cannot open" },
  ],
});
const typed: Record<string, string> = {
  matches: "contrast",
  host: "weba",
  address: "localhost:5173",
  search: "wcag focus ring",
};
export default function Prototype({ state }: PrototypeProps) {
  if (state === "error")
    return (
      <Surface className="w-max p-1">
        <BrowserAddressError message={addressProblemMessage("scheme")} onEdit={fixtureAction} />
      </Surface>
    );
  const items = addressSuggestions(typed[state] ?? "contrast", addressFixtures);
  return (
    <Surface className="w-full max-w-190 p-1">
      <Command shouldFilter={false} value={items[0]?.id} className="h-auto bg-transparent p-0">
        <BrowserAddressSuggestions items={items} active={items[0]?.id} onChoose={fixtureAction} />
      </Command>
    </Surface>
  );
}
