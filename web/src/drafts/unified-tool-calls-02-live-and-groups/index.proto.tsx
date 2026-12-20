import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { Layers } from "@compozy/ui/icons";
import { useId, useState } from "react";

import { Eyebrow, PillGroup, ToolCallRow, TranscriptDisclosure } from "@compozy/ui";

import { agyEntries, failedSchemaRead, internalReads } from "../unified-tool-calls-shared/agy";
import { matchesCall } from "../unified-tool-calls-shared/details";
import { calls, liveCalls, permissions } from "../unified-tool-calls-shared/fixtures";
import { AgentTurn, UnifiedTranscriptFrame, UserTurn } from "../unified-tool-calls-shared/frame";
import { UnifiedWorkGroup } from "../unified-tool-calls-shared/group";
import { PermissionReceipt } from "../unified-tool-calls-shared/permissions";
import type { ToolFixture, WorkEntry } from "../unified-tool-calls-shared/types";
import {
  countLabel,
  transcriptCopy,
  type TranscriptLocale,
} from "../unified-tool-calls-shared/use-transcript-copy";

export const meta = definePrototype({
  title: "Mixed Work Groups, Internal Folding & Live Stream",
  spec: "unified-tool-calls",
  surface: "S2",
  route: "/sessions/sess-agy-content",
  states: [
    { id: "before-after", label: "AGY session before and after" },
    { id: "mixed-group-collapsed", label: "Semantic work summary" },
    { id: "mixed-group-expanded", label: "Thoughts, tools and internal setup reads" },
    { id: "failed-internal-read", label: "Visible schema read failure" },
    { id: "live-stream", label: "Live tool input and output" },
  ],
});

const approvals = [permissions.matched, permissions.matchedHosted];

function previousRowDisplay(call: ToolFixture, locale: TranscriptLocale) {
  const en = locale === "en";
  const failed = call.outcome === "failed";
  const shell = call.category === "execute";
  const verb = shell
    ? transcriptCopy[locale].verbs.execute[1]
    : en
      ? "Used tool"
      : "Usou ferramenta";
  let preview = `${en ? "File" : "Arquivo"} ${call.target}`;
  if (call.category === "mcp") {
    preview = `${en ? "MCP Tool" : "Ferramenta MCP"} ${call.input?.ToolName}`;
  } else if (shell) {
    preview = failed
      ? en
        ? `Command exited with code ${call.exitCode}. failed`
        : `O comando terminou com código ${call.exitCode}. falhou`
      : (call.command?.split("\n")[0] ?? "");
  }
  const approval = approvals.find(item => matchesCall(item, call.id));
  const once = approval?.decision === "allow-once" ? (en ? " once" : " uma vez") : "";
  const receipt = approval ? { ...approval, subject: `${preview}${once} — ${preview}` } : undefined;
  return { verb, preview, status: failed ? ("failed" as const) : ("success" as const), receipt };
}

function PreviousToolRow({ call, locale }: { call: ToolFixture; locale: TranscriptLocale }) {
  const { verb, preview, status, receipt } = previousRowDisplay(call, locale);
  return (
    <>
      <ToolCallRow icon={null} toolName={verb} preview={preview} status={status} />
      {receipt ? <PermissionReceipt permission={receipt} /> : null}
    </>
  );
}

function PreviousGroup({ locale }: { locale: TranscriptLocale }) {
  const [open, setOpen] = useState(true);
  const id = useId();
  const t = transcriptCopy[locale];
  const tools = agyEntries.filter((entry): entry is ToolFixture => !("thought" in entry));
  const summary = [
    locale === "en" ? `${tools.length} tools` : countLabel(t, "tools", tools.length),
    countLabel(t, "thoughts", agyEntries.length - tools.length),
    countLabel(t, "failed", tools.filter(call => call.outcome === "failed").length),
  ];
  return (
    <>
      <TranscriptDisclosure
        aria-controls={open ? id : undefined}
        expanded={open}
        icon={<Layers className="size-3.5" aria-hidden="true" />}
        label={summary.join(" · ")}
        className="tabular-nums [&>span:last-child]:whitespace-normal"
        onToggle={() => setOpen(!open)}
      />
      {open ? (
        <div id={id} className="session-rail min-w-0">
          {agyEntries.map(entry => (
            <div key={entry.id} className="session-rail-step">
              {"thought" in entry ? (
                <p className="px-1 py-1 text-transcript-body leading-prose wrap-anywhere text-subtle">
                  {entry.thought}
                </p>
              ) : (
                <PreviousToolRow call={entry} locale={locale} />
              )}
            </div>
          ))}
        </div>
      ) : null}
    </>
  );
}

export function BeforeAfter() {
  return (
    <UnifiedTranscriptFrame title="AGY · Revisar a agenda">
      {locale => (
        <>
          <UserTurn>Compare os 24 posts agendados com os roteiros e as legendas locais.</UserTurn>
          <div className="grid min-w-0 items-start gap-5 lg:-mx-24 lg:grid-cols-2 xl:-mx-48 2xl:-mx-64">
            <section className="min-w-0">
              <Eyebrow className="mb-1 block px-1 text-subtle">
                {locale === "en" ? "Before" : "Antes"}
              </Eyebrow>
              <div className="max-h-[34dvh] overflow-y-auto lg:max-h-none lg:overflow-visible">
                <PreviousGroup locale={locale} />
              </div>
            </section>
            <section className="min-w-0 border-t border-line-soft pt-4 lg:border-t-0 lg:border-l lg:pt-0 lg:pl-5">
              <Eyebrow className="mb-1 block px-1 text-fg">
                {locale === "en" ? "After" : "Depois"}
              </Eyebrow>
              <UnifiedWorkGroup entries={agyEntries} permissions={approvals} defaultExpanded />
            </section>
          </div>
        </>
      )}
    </UnifiedTranscriptFrame>
  );
}

// A shorter review keeps the original order and ends with a denied publication.
const setupReads = internalReads.slice(0, 3);
const reviewIds = new Set([
  ...setupReads.map(read => read.id),
  calls.workspaceRead.id,
  calls.toolSearch.id,
  calls.listPosts.id,
  calls.failedShell.id,
  ...[29, 30, 31, 33, 35, 37, 39, 41, 43, 45, 47, 49, 51].map(n => `read-post_0${n}`),
  ...[30, 32, 34, 36, 38, 40, 42, 44, 46, 48, 50].map(n => `ls-post_0${n}`),
  ...[29, 30, 31, 32, 33, 35, 37, 39, 41, 43, 45, 47, 49, 51, 52].map(n => `get-post_0${n}`),
]);
const mixedEntries: readonly WorkEntry[] = [
  ...agyEntries.filter(entry => "thought" in entry || reviewIds.has(entry.id)),
  calls.declined,
];

function MixedReview({ expanded }: { expanded: boolean }) {
  return (
    <UnifiedTranscriptFrame title="Revisar e publicar">
      <UserTurn>Confira os roteiros e as legendas. Tente publicar o post 029.</UserTurn>
      <UnifiedWorkGroup
        entries={mixedEntries}
        permissions={[...approvals, permissions.denied]}
        defaultExpanded={expanded}
      />
      <AgentTurn>
        A política bloqueou a publicação do post 029. O roteiro não informa a duração, o post 031
        ficou indisponível e a pasta de legendas do post 032 não existe.
      </AgentTurn>
    </UnifiedTranscriptFrame>
  );
}

export function MixedGroupCollapsed() {
  return <MixedReview expanded={false} />;
}

export function MixedGroupExpanded() {
  return <MixedReview expanded />;
}

export function FailedInternalRead() {
  return (
    <UnifiedTranscriptFrame title="Localizar a agenda">
      <UserTurn>Veja se a ferramenta de agenda está disponível neste ambiente.</UserTurn>
      <UnifiedWorkGroup
        defaultExpanded
        expandedCallId={failedSchemaRead.id}
        entries={[
          ...setupReads,
          calls.workspaceRead,
          { id: "schema", thought: "Vou verificar o schema da agenda no cache do AGY." },
          { ...failedSchemaRead, absorbed: false },
        ]}
      />
      <AgentTurn>
        O cache não contém `content_get_schedule.json`. O arquivo do projeto descreve outra
        ferramenta, `content_get_post`.
      </AgentTurn>
    </UnifiedTranscriptFrame>
  );
}

const phases = {
  "tool-input-start": {
    id: calls.listPosts.id,
    toolName: calls.listPosts.toolName,
    category: calls.listPosts.category,
    friendlyVerb: calls.listPosts.friendlyVerb,
    outcome: "running",
  },
  "tool-input-available": { ...calls.listPosts, outcome: "running", output: undefined },
  "tool-output-available": calls.listPosts,
} satisfies Record<string, ToolFixture>;

type Phase = keyof typeof phases;

export function LiveStream() {
  const [phase, setPhase] = useState<Phase>("tool-input-start");
  return (
    <UnifiedTranscriptFrame title="Consultar publicações" isRunning>
      {locale => (
        <>
          <UserTurn>Liste os posts agendados e confira a data da primeira publicação.</UserTurn>
          <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
            <PillGroup<Phase>
              aria-label={locale === "en" ? "Stream phase" : "Fase da transmissão"}
              size="sm"
              value={phase}
              onChange={setPhase}
              items={[
                { value: "tool-input-start", label: locale === "en" ? "Start" : "Início" },
                { value: "tool-input-available", label: locale === "en" ? "Input" : "Entrada" },
                { value: "tool-output-available", label: locale === "en" ? "Output" : "Saída" },
              ]}
            />
            <code className="text-transcript-meta text-subtle">{phase}</code>
          </div>
          <div className="min-w-0">
            <UnifiedWorkGroup
              defaultExpanded
              permissions={approvals}
              entries={[
                liveCalls["output-available"],
                { id: "filter", thought: "Vou filtrar as publicações pelo status de agendamento." },
                phases[phase],
              ]}
              activity={phase === "tool-output-available" ? "thinking" : "running"}
            />
            <p role="status" className="mt-3 px-1 text-small-body text-subtle">
              {locale === "en" ? "Working · Thinking" : "Trabalhando · Pensando"}
            </p>
          </div>
        </>
      )}
    </UnifiedTranscriptFrame>
  );
}

export default function LiveAndGroupsPrototype({ state }: PrototypeProps) {
  switch (state) {
    case "mixed-group-collapsed":
      return <MixedGroupCollapsed />;
    case "mixed-group-expanded":
      return <MixedGroupExpanded />;
    case "failed-internal-read":
      return <FailedInternalRead />;
    case "live-stream":
      return <LiveStream />;
    default:
      return <BeforeAfter />;
  }
}
