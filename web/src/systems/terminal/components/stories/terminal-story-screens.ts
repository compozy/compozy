import { ESC, sgr } from "./terminal-scripted-socket";

/**
 * What real programs print, as bytes. Each screen puts a different load on the palette, the row
 * height and the padding: dense logs, colored blocks, box drawing and full-screen programs.
 */
const PROMPT = `${sgr("36", "atlas-api")} ${sgr("35", "main")} ${sgr("32", "❯")} `;

function lines(...rows: string[]): string {
  return rows.map(row => `${row}\r\n`).join("");
}

/** A program that owns the whole screen, without the shell's history around it. */
function fullScreen(rows: readonly string[]): string {
  return `${ESC}[?1049h${ESC}[2J${ESC}[H${rows.join("\r\n")}`;
}

const dim = (text: string) => sgr("90", text);
const green = (text: string) => sgr("32", text);
const red = (text: string) => sgr("31", text);
const cyan = (text: string) => sgr("36", text);
const yellow = (text: string) => sgr("33", text);

export const TEST_RUN_SCREEN = [
  PROMPT,
  lines(
    "bun run test",
    dim("$ vitest run --reporter=default"),
    "",
    ` ${sgr("1;7;36", " RUN ")} ${cyan("v4.0.6")} ${dim("~/dev/atlas-api")}`,
    "",
    ` ${green("✓")} src/journal/journal-store.test.ts ${dim("(24 tests)")} ${green("312ms")}`,
    ` ${green("✓")} src/journal/journal-query.test.ts ${dim("(18 tests)")} ${green("184ms")}`,
    ` ${green("✓")} src/orders/order-reducer.test.ts ${dim("(41 tests)")} ${green("96ms")}`,
    ` ${green("✓")} src/orders/order-totals.test.ts ${dim("(12 tests)")} ${green("41ms")}`,
    ` ${green("✓")} src/payments/refund.test.ts ${dim("(9 tests)")} ${yellow("1204ms")}`,
    `   ${dim("✓")} settles a partial refund after the capture ${yellow("1108ms")}`,
    ` ${green("✓")} src/http/router.test.ts ${dim("(33 tests)")} ${green("220ms")}`,
    ""
  ),
  ` ${yellow("❯")} src/http/stream.test.ts ${dim("(16 tests)")}\r\n`,
  `   ${yellow("❯")} resumes from the last sequence after a drop\r\n\r\n`,
  ` ${sgr("1", "Test Files")}  ${green("6 passed")} ${dim("(8)")}\r\n`,
  `      ${sgr("1", "Tests")}  ${green("137 passed")} ${dim("(153)")}\r\n`,
  `   ${sgr("1", "Duration")}  4.18s`,
].join("");

export const GIT_DIFF_SCREEN = [
  PROMPT,
  lines(
    "git diff",
    sgr("1", "diff --git a/src/journal/journal-store.ts b/src/journal/journal-store.ts"),
    sgr("1", "index 41f0c2e..9b7d310 100644"),
    sgr("1", "--- a/src/journal/journal-store.ts"),
    sgr("1", "+++ b/src/journal/journal-store.ts"),
    `${cyan("@@ -48,9 +48,12 @@")} export function createJournalStore(db: Database) {`,
    "   const insert = db.prepare(INSERT_ENTRY);",
    "",
    "   return {",
    red("-    append(entry: JournalEntry) {"),
    red("-      insert.run(entry.id, entry.command, entry.startedAt);"),
    green("+    append(entry: JournalEntry): number {"),
    green("+      const { changes } = insert.run(entry.id, entry.command, entry.startedAt);"),
    green('+      if (changes === 0) throw new JournalError("duplicate entry", entry.id);'),
    green("+      return changes;"),
    "     },",
    `${cyan("@@ -71,4 +74,8 @@")} export function createJournalStore(db: Database) {`,
    "     list(limit = 50) {",
    red("-      return selectRecent.all(limit);"),
    green("+      return selectRecent.all(Math.min(limit, MAX_PAGE)).map(toEntry);"),
    "     },",
    "   };",
    " }"
  ),
  PROMPT,
].join("");

const SOURCE = [
  `${sgr("35", "package")} journal`,
  "",
  `${sgr("35", "import")} (`,
  `\t${green('"context"')}`,
  `\t${green('"database/sql"')}`,
  `\t${green('"fmt"')}`,
  ")",
  "",
  dim("// Append records one finished command. The id is unique, so a replay changes nothing."),
  `${sgr("35", "func")} (s *Store) ${sgr("34", "Append")}(ctx context.Context, e Entry) ${yellow("error")} {`,
  `\ttx, err := s.db.${sgr("34", "BeginTx")}(ctx, ${sgr("33", "nil")})`,
  `\t${sgr("35", "if")} err != ${sgr("33", "nil")} {`,
  `\t\t${sgr("35", "return")} fmt.${sgr("34", "Errorf")}(${green('"begin journal append: %w"')}, err)`,
  "\t}",
  `\t${sgr("35", "defer")} tx.${sgr("34", "Rollback")}()`,
  "",
  `\t${sgr("35", "if")} _, err := tx.${sgr("34", "ExecContext")}(ctx, insertEntry, e.ID, e.Command, e.StartedAt); err != ${sgr("33", "nil")} {`,
  `\t\t${sgr("35", "return")} fmt.${sgr("34", "Errorf")}(${green('"insert journal entry %s: %w"')}, e.ID, err)`,
  "\t}",
  `\t${sgr("35", "return")} tx.${sgr("34", "Commit")}()`,
  "}",
];

/** A full-screen editor on a grid of this size: text, empty rows, a status bar and a command line. */
export function editorScreen(cols: number, rows: number): string {
  const text = SOURCE.map(
    (line, index) => `${dim(String(index + 1).padStart(4))} ${line.replaceAll("\t", "    ")}`
  );
  const empty = Array.from({ length: rows - 2 - text.length }, () => sgr("34", "~"));
  const left = " NORMAL  internal/journal/store.go";
  const right = "go  utf-8  12:9  57% ";
  const bar = sgr("7", left + right.padStart(cols - left.length));
  return `${fullScreen([...text, ...empty, bar, '"internal/journal/store.go" 21L, 612B'])}${ESC}[12;10H`;
}

const PROCESSES = [
  ["48112", "S", "38.4", "2.1", "0:41.22", "node vite dev --port 5173"],
  ["48240", "R", "22.7", "1.4", "0:12.90", "vitest run --reporter=default"],
  ["47002", "S", "9.3", "3.8", "4:08.17", "postgres: atlas atlas_api 127.0.0.1 idle"],
  ["46991", "S", "4.1", "0.9", "1:22.05", "compozy daemon start"],
  ["47118", "S", "2.2", "0.6", "0:33.48", "redis-server 127.0.0.1:6379"],
  ["48301", "S", "0.7", "0.2", "0:00.91", "zsh"],
  ["48377", "R", "0.7", "0.1", "0:00.12", "htop"],
] as const;

function meter(label: string, value: number, note: string): string {
  const width = 34;
  const used = Math.round((value / 100) * width);
  const low = Math.ceil(used * 0.7);
  const bar = green("|".repeat(low)) + red("|".repeat(used - low)) + " ".repeat(width - used);
  return `  ${cyan(label.padStart(3))}${sgr("1", "[")}${bar}${dim(note.padStart(12))}${sgr("1", "]")}`;
}

/** A full-screen monitor: meters, a table with a selected row and a bar of keys. */
export function monitorScreen(cols: number, rows: number): string {
  const head = [
    `${meter("0", 62, "62.1%")}   Tasks: ${sgr("1", "412")}, ${green("1893")} thr; ${green("3")} running`,
    `${meter("1", 38, "38.4%")}   Load average: ${sgr("1", "3.12")} 2.87 2.40`,
    `${meter("2", 21, "21.0%")}   Uptime: ${sgr("1", "6 days, 04:12:51")}`,
    meter("Mem", 71, "22.8G/32.0G"),
    meter("Swp", 8, "0.6G/8.0G"),
    "",
    sgr("30;42", "    PID S  CPU% MEM%   TIME+   Command".padEnd(cols)),
  ];
  const table = PROCESSES.map(([pid, state, cpu, memory, time, command], index) => {
    const row = `  ${pid} ${state} ${cpu.padStart(5)} ${memory.padStart(4)} ${time.padStart(8)}  ${command}`;
    return index === 0 ? sgr("30;46", row.padEnd(cols)) : row;
  });
  const keys = ["Help", "Setup", "Search", "Filter", "Tree", "SortBy", "Nice-", "Nice+", "Kill"]
    .map((name, index) => `F${index + 1}${sgr("30;46", name.padEnd(6))}`)
    .join("");
  const empty = Array.from({ length: rows - head.length - table.length - 1 }, () => "");
  return `${fullScreen([...head, ...table, ...empty, keys])}${ESC}[?25l`;
}

export const SUDO_SCREEN = [
  PROMPT,
  lines("sudo systemctl restart atlas-worker"),
  "[sudo] password for atlas: ",
].join("");

export const FAILED_BUILD_SCREEN = [
  PROMPT,
  lines(
    "exec make gate",
    dim("gate: classifying the diff against the merge base"),
    `gate: go lane → ${yellow("go-lint")} + ${yellow("go test -race")}`,
    `ok   internal/terminal          2.148s`,
    `ok   internal/terminal/pty      0.912s`,
    `${red("--- FAIL: TestStoreAppendDuplicate")} (0.03s)`,
    "    store_test.go:88: append returned nil, want a duplicate entry error",
    red("FAIL"),
    `${red("FAIL")} internal/journal           0.341s`,
    `ok   internal/store             4.021s`,
    `${sgr("1;31", "gate: FAIL")}  1 package failed`,
    `make: *** [Makefile:142: gate] Error 1`
  ),
].join("");

export const SUCCESS_SCREEN = [
  PROMPT,
  lines(
    "exec bun run build",
    `${sgr("36", "vite v7.2.1")} ${green("building for production...")}`,
    `${green("✓")} 2418 modules transformed.`,
    `${dim("dist/")}index.html                   ${sgr("1", "1.84 kB")} ${dim("│ gzip:  0.79 kB")}`,
    `${dim("dist/assets/")}index-CkP2a9.css     ${sgr("1", "88.12 kB")} ${dim("│ gzip: 14.30 kB")}`,
    `${dim("dist/assets/")}index-D8f0Lm.js     ${sgr("1", "412.67 kB")} ${dim("│ gzip: 128.4 kB")}`,
    green("✓ built in 6.42s")
  ),
].join("");
