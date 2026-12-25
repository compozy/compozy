import { calls } from "./fixtures";
import type { ToolFixture, WorkEntry } from "./types";

function schemaRead(server: string, tool: string): ToolFixture {
  const path = `../../../.local/share/agy-acp-quotio/cache/mcp/${server}/${tool}.json`;
  return {
    id: "schema-" + tool,
    toolName: "read_file",
    category: "read",
    outcome: "completed",
    target: path,
    input: { Path: path },
    visibility: "internal",
    firstLine: 1,
    output: JSON.stringify({ name: tool, inputSchema: { type: "object" } }, null, 2),
  };
}

export const internalReads = [
  schemaRead("compozy-hosted-tools", "compozy__tool_search"),
  schemaRead("compozy-hosted-tools", "compozy__tool_describe"),
  schemaRead("pedronauck_app", "content_list_posts"),
  schemaRead("pedronauck_app", "content_get_post"),
];

export const failedSchemaRead: ToolFixture = {
  ...schemaRead("pedronauck_app", "content_get_schedule"),
  outcome: "failed",
  visibility: "visible",
  absorbed: true,
  output: undefined,
  error: "ENOENT: no such file or directory, open 'content_get_schedule.json'",
};

const reviews = [
  ["fala", "Vou comparar o roteiro com a primeira publicação de amanhã."],
  ["agentes", "O segundo vídeo precisa da legenda que está no diretório local."],
  ["contexto", "Vou conferir se há duas versões do mesmo roteiro."],
  ["repositorio", "Preciso verificar se o arquivo foi renomeado no último commit."],
  ["memoria", "Vou comparar a duração do áudio com a janela de publicação."],
  ["automacao", "A próxima publicação tem um vídeo e uma capa."],
  ["terminal", "Vou procurar a transcrição usada no corte do terminal."],
  ["revisao", "A data do roteiro parece anterior à última revisão."],
  ["galeria", "Vou verificar se a galeria contém o arquivo de capa."],
  ["teste", "Vou conferir o roteiro de testes antes de comparar a agenda."],
  ["extensoes", "Este vídeo também tem uma versão curta."],
  ["fluxos", "Vou comparar o título do fluxo com a versão agendada."],
  ["sessao", "A publicação da sessão tem um arquivo de áudio separado."],
  ["modelos", "Vou verificar qual roteiro corresponde ao vídeo sobre modelos."],
  ["permissoes", "Preciso conferir se a descrição ainda cita o exemplo anterior."],
  ["eventos", "Vou procurar a versão com o novo gancho."],
  ["ferramentas", "A sequência de ferramentas usa um exemplo de busca."],
  ["historico", "Vou comparar o histórico local com a publicação salva."],
  ["comandos", "A legenda precisa manter as aspas dos comandos."],
  ["prototipos", "Vou conferir se a miniatura corresponde ao protótipo atual."],
  ["atalhos", "Preciso confirmar a ordem dos atalhos no roteiro."],
  ["controle", "Vou conferir a duração da demonstração."],
  ["auditoria", "O penúltimo vídeo usa a captura de permissões."],
  ["resumo", "Vou comparar o último roteiro antes de fechar a lista."],
] as const;

function reviewPost([slug, thought]: (typeof reviews)[number], index: number): WorkEntry[] {
  const id = "post_" + String(index + 29).padStart(3, "0");
  const path = `content/lab/${slug}.txt`;
  const list = `ls -la content/exports/${slug}`;
  const command = `python3 -c "
from pathlib import Path
p = Path('${path}')
print(p.stat().st_size)"`;
  const size = 2541 + index * 37;
  const post: ToolFixture = {
    ...calls.getPost,
    id: "get-" + id,
    target: id,
    input: { ...calls.getPost.input, Arguments: { id } },
    output: JSON.stringify({ id, status: "scheduled", slug }),
  };
  const read: ToolFixture = {
    ...calls.read,
    id: "read-" + id,
    target: path,
    input: { Path: path, Limit: 1 },
    output: index === 0 ? calls.read.output.split("\n")[0] : `# ${slug} · ${id}`,
  };
  const files: ToolFixture = {
    ...calls.ls,
    id: "ls-" + id,
    target: "content/exports/" + slug,
    command: list,
    items: [`${slug}.srt`],
    input: { CommandLine: list },
    output: `-rw-r--r--  1 pedro  staff  ${size} Dec 20 09:10 ${slug}.srt`,
  };
  const measure: ToolFixture = {
    ...calls.git,
    id: "measure-" + id,
    target: 'python3 -c "…"',
    command,
    durationMs: 52 + index,
    input: { CommandLine: command, Cwd: calls.git.cwd },
    output: String(size),
  };
  return [
    { id: "thought-" + id, thought },
    index === 2
      ? {
          ...post,
          outcome: "failed",
          absorbed: true,
          output: undefined,
          error: "Post unavailable (HTTP 503)",
        }
      : post,
    read,
    index === 3
      ? {
          ...files,
          outcome: "failed",
          absorbed: true,
          items: undefined,
          output: undefined,
          exitCode: 1,
          error: `ls: ${files.target}: No such file or directory`,
        }
      : files,
    index === 0 ? { ...calls.failedShell, absorbed: true } : measure,
  ];
}

// Two setup blocks and 24 post reviews. Each thought precedes four calls.
export const agyEntries: readonly WorkEntry[] = [
  { id: "discover", thought: "Vou conferir quais ferramentas dão acesso à agenda de publicações." },
  internalReads[0],
  internalReads[1],
  failedSchemaRead,
  calls.workspaceRead,
  { id: "schedule", thought: "A agenda não tem um schema próprio. Vou buscar os posts agendados." },
  calls.toolSearch,
  internalReads[2],
  internalReads[3],
  calls.listPosts,
  ...reviews.flatMap(reviewPost),
];
