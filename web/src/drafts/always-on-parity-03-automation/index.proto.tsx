import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { Zap } from "@compozy/ui/icons";
import { useState } from "react";

import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { DraftLanguage } from "../always-on-parity-shared/locale";
import { PROJECT } from "../always-on-parity-shared/world";
import type { CheckKind } from "./copy";
import { DetailPage } from "./detail-page";
import { JobEditor, TriggerEditor, type EditorFocus } from "./editor";
import type { CheckResult } from "./hooks/use-check-first-section";
import type { DetailSubject } from "./hooks/use-detail-subject";
import { useDetailTopbar } from "./hooks/use-detail-topbar";
import type { ThenRunState } from "./then-run-state";

export const meta = definePrototype({
  title: "Automation editor",
  spec: "always-on-parity",
  surface: "Check first, filters, then run and history (S28)",
  route: "/automations/jobs/$id",
  states: [
    { id: "check-first", label: "Check first, before a test" },
    { id: "check-changed", label: "The test found changes" },
    { id: "check-quiet", label: "The check of an extension found no change" },
    { id: "check-refused", label: "The address is private" },
    { id: "check-script", label: "The script changed after its approval" },
    { id: "then-run", label: "Then run one allowed action" },
    { id: "then-run-permission", label: "The action needs permission" },
    { id: "then-run-missing", label: "The action is not there any more" },
    { id: "trigger-file", label: "File changed, with a filter and a sample" },
    { id: "trigger-issue", label: "New GitHub issue, the sample loads" },
    { id: "github-missing", label: "The GitHub extension is missing" },
    { id: "history", label: "Runs, with one line for quiet checks" },
    { id: "discarded", label: "Events that the filter stopped" },
    { id: "trigger-off", label: "The trigger turned off, with the reason" },
  ],
});

interface Scene {
  subject: DetailSubject;
  editor?: boolean;
  focus?: EditorFocus;
  check?: CheckKind;
  result?: CheckResult;
  thenRun?: ThenRunState;
}

const SCENES: Record<string, Scene> = {
  "check-first": { subject: "job", editor: true, focus: "check" },
  "check-changed": { subject: "job", editor: true, focus: "check", result: "changed" },
  "check-quiet": {
    subject: "job",
    editor: true,
    focus: "check",
    check: "extension",
    result: "quiet",
  },
  "check-refused": { subject: "job", editor: true, focus: "check", result: "refused" },
  "check-script": { subject: "job", editor: true, focus: "check", check: "script" },
  "then-run": { subject: "job", editor: true, focus: "then-run" },
  "then-run-permission": {
    subject: "job",
    editor: true,
    focus: "then-run",
    thenRun: "needs-permission",
  },
  "then-run-missing": { subject: "job", editor: true, focus: "then-run", thenRun: "missing" },
  "trigger-file": { subject: "file", editor: true, focus: "filter" },
  "trigger-issue": { subject: "issue", editor: true, focus: "filter" },
  "github-missing": { subject: "issue", editor: true, focus: "starts" },
  history: { subject: "job" },
  discarded: { subject: "issue" },
  "trigger-off": { subject: "issue" },
};

function Automation({ state }: { state: string }) {
  const scene = SCENES[state] ?? SCENES["check-first"]!;
  const [editing, setEditing] = useState(scene.editor ?? false);
  const topbar = useDetailTopbar(scene.subject, () => setEditing(true));
  const close = () => setEditing(false);
  const { focus = "check", check = "http", result = "none", thenRun = "chosen" } = scene;

  return (
    <DraftShell
      app="automations"
      glyph={<Zap />}
      notifications={0}
      overlay={
        !editing ? null : scene.subject === "job" ? (
          <JobEditor
            check={check}
            focus={focus}
            onClose={close}
            result={result}
            scriptChanged={state === "check-script"}
            thenRun={thenRun}
          />
        ) : (
          <TriggerEditor
            focus={scene.editor ? focus : "filter"}
            githubMissing={state === "github-missing"}
            onClose={close}
            sampleLoading={state === "trigger-issue"}
            template={scene.subject}
          />
        )
      }
      scope={PROJECT}
      sessionBadge={0}
      title="Automations"
      topbar={topbar}
    >
      <DetailPage
        ruleOpen={scene.editor === true}
        off={state === "trigger-off"}
        startedEvent={state === "discarded" ? "1285" : undefined}
        subject={scene.subject}
      />
    </DraftShell>
  );
}

export default function AutomationDraft({ state }: PrototypeProps) {
  return (
    <DraftLanguage>
      <Automation key={state} state={state} />
    </DraftLanguage>
  );
}
