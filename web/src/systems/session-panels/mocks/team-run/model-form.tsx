/** The model form of a member, without the settings that the real form reads from the daemon. */
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_team";
import { Button, Field, FieldLabel } from "@compozy/ui";
import { useState } from "react";

import {
  RuntimeSelector,
  type RuntimeModelOption,
  type RuntimeProviderOption,
  type RuntimeSelectorValue,
} from "@/systems/runtime/components/runtime-selector";

import type { TeamMember } from "../../lib/team-run/types";

const PROVIDERS: RuntimeProviderOption[] = [
  { id: "claude", name: "Claude", runtime_provider: "claude", harness: "acp" },
  { id: "codex", name: "Codex", runtime_provider: "codex", harness: "acp" },
];

const EFFORTS = ["low", "medium", "high"] as const;

const MODELS: RuntimeModelOption[] = [
  { id: "claude-opus-5-6", provider: "claude", name: "Opus 5.6" },
  { id: "gpt-6-3-astra", provider: "codex", name: "GPT-6.3 Astra" },
].map(model => ({
  ...model,
  efforts: [...EFFORTS],
  availability: "live",
  curated: true,
  supports_tools: true,
}));

export function ModelForm({ member }: { member: TeamMember }) {
  const locale = useLocale();
  const provider = member.provider ?? "claude";
  const [value, setValue] = useState<RuntimeSelectorValue>({
    provider,
    model: MODELS.find(model => model.provider === provider)?.id ?? "",
    reasoning_effort: "high",
  });
  return (
    <form className="flex min-w-0 flex-col gap-2.5" onSubmit={event => event.preventDefault()}>
      <Field>
        <FieldLabel htmlFor="member-model">{m.swarm_team_model({}, { locale })}</FieldLabel>
        <RuntimeSelector
          models={MODELS}
          onChange={setValue}
          providers={PROVIDERS}
          triggerId="member-model"
          value={value}
        />
      </Field>
      <div className="flex justify-end border-t border-line pt-2.5">
        <Button size="sm" type="submit" variant="primary">
          Save model
        </Button>
      </div>
    </form>
  );
}
