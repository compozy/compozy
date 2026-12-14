import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { useState } from "react";

import { providerDraftFromEntry } from "@/systems/settings/lib/provider-draft";
import {
  vertexAdcFixture,
  vertexGeminiFixture,
  vertexUnsupportedFixture,
} from "@/systems/settings/mocks/vertex-provider-fixture";
import { ProviderVertexFields } from "./provider-edit-form-vertex-fields";

export const meta = definePrototype({
  title: "Google Vertex AI provider settings",
  states: [
    { id: "adc", label: "Application Default Credentials" },
    { id: "express", label: "Express Mode" },
    { id: "unsupported", label: "Unsupported provider" },
  ],
});

export default function Prototype({ state }: PrototypeProps) {
  const entry =
    state === "unsupported"
      ? vertexUnsupportedFixture
      : state === "express"
        ? vertexGeminiFixture
        : vertexAdcFixture;
  const [draft, setDraft] = useState(() => providerDraftFromEntry(entry));
  return <ProviderVertexFields draft={draft} onChange={setDraft} />;
}
