import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { BrowserVault } from "../integrated-browser-shared/vault";

export const meta = definePrototype({
  title: "Browser secrets",
  spec: "integrated-browser",
  surface: "S9",
  route: "/vault?namespace=browser",
  roles: ["operator", "viewer"],
  states: [
    { id: "list", label: "Browser namespace" },
    { id: "empty", label: "No browser secrets" },
    { id: "loading", label: "Loading metadata" },
    { id: "create", label: "New browser secret" },
    { id: "edit", label: "Replace an existing secret" },
    { id: "delete", label: "Confirm deletion" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return <BrowserVault key={state + role} state={state} viewer={role === "viewer"} />;
}
