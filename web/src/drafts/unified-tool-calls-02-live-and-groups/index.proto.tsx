import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { Braces, CircleCheck, FolderLock, Layers, Radio, type LucideIcon } from "@compozy/ui/icons";
import { useId, useState } from "react";

import { Eyebrow, Pill, PillGroup, ToolCallRow, TranscriptDisclosure, cn } from "@compozy/ui";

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
const agyCalls = agyEntries.filter((entry): entry is ToolFixture => !("thought" in entry));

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
      {receipt ? <PermissionReceipt permission={receipt} standalone /> : null}
    </>
  );
}

function PreviousGroup({ locale }: { locale: TranscriptLocale }) {
  const [open, setOpen] = useState(true);
  const id = useId();
  const t = transcriptCopy[locale];
  const summary = [
    locale === "en" ? `${agyCalls.length} tools` : countLabel(t, "tools", agyCalls.length),
    countLabel(t, "thoughts", agyEntries.length - agyCalls.length),
    countLabel(t, "failed", agyCalls.filter(call => call.outcome === "failed").length),
  ];
  return (
    <>
      <TranscriptDisclosure
        aria-controls={open ? id : undefined}
        expanded={open}
        icon={<Layers className="size-3.5" aria-hidden="true" />}
        label={summary.join(" · ")}
        className="min-h-7 py-1 tabular-nums [&>span:last-child]:whitespace-normal"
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

function ComparisonHeading({
  locale,
  after = false,
}: {
  locale: TranscriptLocale;
  after?: boolean;
}) {
  const en = locale === "en";
  const folded = after ? internalReads.length : 0;
  const visible = agyCalls.length - folded;
  return (
    <header className="sticky top-0 z-10 mb-3 flex flex-wrap items-center gap-x-3 gap-y-1.5 border-b border-line-soft bg-canvas px-1 py-2.5">
      <h2 className="flex items-center">
        <Eyebrow className={after ? "text-fg" : "text-subtle"}>
          {after ? (en ? "After" : "Depois") : en ? "Before" : "Antes"}
        </Eyebrow>
      </h2>
      <div className="ml-auto flex items-center gap-2 text-transcript-meta leading-5 text-subtle tabular-nums">
        <span>{en ? `${visible} visible calls` : `${visible} chamadas visíveis`}</span>
        {after ? (
          <Pill size="xs" title={countLabel(transcriptCopy[locale], "internal", folded)}>
            <FolderLock aria-hidden="true" />
            {en ? `${folded} folded` : `${folded} recolhidas`}
          </Pill>
        ) : null}
      </div>
    </header>
  );
}

export function BeforeAfter() {
  return (
    <UnifiedTranscriptFrame title="AGY · Revisar a agenda">
      {locale => (
        <div className="flex w-full min-w-0 flex-col gap-4 self-center lg:w-[calc(100vw-5rem)] lg:max-w-7xl">
          <UserTurn>Compare os 24 posts agendados com os roteiros e as legendas locais.</UserTurn>
          <div className="grid min-w-0 gap-y-5 lg:grid-cols-2">
            <section className="min-w-0 lg:pr-6 xl:pr-8">
              <ComparisonHeading locale={locale} />
              <div className="max-h-[34dvh] overflow-y-auto lg:max-h-none lg:overflow-visible">
                <PreviousGroup locale={locale} />
              </div>
            </section>
            <section className="min-w-0 lg:border-l lg:border-line-soft lg:pl-6 xl:pl-8">
              <ComparisonHeading locale={locale} after />
              <UnifiedWorkGroup entries={agyEntries} permissions={approvals} defaultExpanded />
            </section>
          </div>
        </div>
      )}
    </UnifiedTranscriptFrame>
  );
}

// Keep the same turn and summary when the reviewer expands or collapses the group.
const setupReads = internalReads.slice(0, 3);
const reviewIds = new Set([
  ...setupReads.map(read => read.id),
  calls.workspaceRead.id,
  calls.toolSearch.id,
  calls.listPosts.id,
  ...[29, 30, 31, 33, 35, 37, 39, 41, 43, 45, 47, 49, 51].map(n => `read-post_0${n}`),
  ...[32, 34, 36, 38, 40, 42, 44, 46, 48].map(n => `ls-post_0${n}`),
  ...[29, 30, 31, 32, 33, 35, 37, 39, 41, 43, 45, 47, 49, 50, 52].map(n => `get-post_0${n}`),
]);
const mixedEntries: readonly WorkEntry[] = [
  ...agyEntries.flatMap<WorkEntry>(entry => {
    if (entry.id === calls.failedShell.id) return [calls.ls, calls.search, calls.failedShell];
    return "thought" in entry || reviewIds.has(entry.id) ? [entry] : [];
  }),
  calls.declined,
];

function MixedReview({ expanded }: { expanded: boolean }) {
  return (
    <UnifiedTranscriptFrame title="Revisar e publicar">
      <UserTurn>Confira os roteiros e as legendas. Tente publicar o post 029.</UserTurn>
      <div className="flex min-w-0 flex-col gap-transcript-turn-gap">
        <UnifiedWorkGroup
          entries={mixedEntries}
          permissions={[...approvals, permissions.denied]}
          defaultExpanded={expanded}
        />
        <div className="min-w-0 border-t border-line-soft px-1 pt-4">
          <AgentTurn>
            **A política bloqueou a publicação do post 029.** Falta a duração em `fala.txt`. O post
            031 ficou indisponível e a pasta de legendas do post 032 não existe.
          </AgentTurn>
        </div>
      </div>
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
      <div className="flex min-w-0 flex-col gap-transcript-turn-gap">
        <UnifiedWorkGroup
          defaultExpanded
          expandedCallId={failedSchemaRead.id}
          entries={[
            calls.workspaceRead,
            { id: "schema", thought: "Vou verificar o schema da agenda no cache do AGY." },
            ...setupReads,
            { ...failedSchemaRead, absorbed: false },
          ]}
        />
        <div className="min-w-0 border-t border-line-soft px-1 pt-4 wrap-anywhere">
          <AgentTurn>
            O cache do AGY não contém `content_get_schedule.json`. O arquivo `custom.json` do
            projeto descreve outra ferramenta, `content_get_post`.
          </AgentTurn>
        </div>
      </div>
    </UnifiedTranscriptFrame>
  );
}

const phases = {
  "tool-input-start": {
    call: {
      id: calls.listPosts.id,
      toolName: calls.listPosts.toolName,
      category: calls.listPosts.category,
      friendlyVerb: calls.listPosts.friendlyVerb,
      server: calls.listPosts.server,
      outcome: "running",
    },
    icon: Radio,
    en: "Waiting for input",
    "pt-BR": "Aguardando parâmetros",
  },
  "tool-input-available": {
    call: { ...calls.listPosts, outcome: "running", output: undefined },
    icon: Braces,
    en: "Checking the schedule",
    "pt-BR": "Consultando a agenda",
  },
  "tool-output-available": {
    call: calls.listPosts,
    icon: CircleCheck,
    en: "Schedule received",
    "pt-BR": "Agenda recebida",
  },
} satisfies Record<
  string,
  { call: ToolFixture; icon: LucideIcon } & Record<TranscriptLocale, string>
>;

type Phase = keyof typeof phases;

export function LiveStream() {
  const [phase, setPhase] = useState<Phase>("tool-input-start");
  const { call, icon: PhaseIcon } = phases[phase];
  const complete = call.outcome === "completed";
  return (
    <UnifiedTranscriptFrame title="Consultar publicações" isRunning>
      {locale => (
        <>
          <UserTurn>Liste os posts agendados e confira a data da primeira publicação.</UserTurn>
          <div className="flex min-w-0 flex-col gap-3">
            <div className="flex min-w-0 flex-col items-start gap-2 border-b border-line-soft px-1 pb-3 @md/transcript:flex-row @md/transcript:items-center @md/transcript:justify-between">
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
              <span
                role="status"
                title={phase}
                className="inline-flex items-center gap-1.5 text-transcript-meta text-muted-foreground"
              >
                <PhaseIcon
                  aria-hidden="true"
                  className={cn("size-3.5", complete ? "text-success" : "text-brand-strong")}
                />
                {phases[phase][locale]}
              </span>
            </div>
            <UnifiedWorkGroup
              defaultExpanded
              expandedCallId={call.id}
              permissions={phase === "tool-input-start" ? [permissions.matched] : approvals}
              entries={[
                liveCalls["output-available"],
                { id: "filter", thought: "Vou filtrar as publicações pelo status de agendamento." },
                call,
              ]}
              activity={complete ? "thinking" : "running"}
            />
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
