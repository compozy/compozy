// Throwaway gate measurement. It records numbers and never asserts.
import {
  mkdirSync,
  mkdtempSync,
  openSync,
  renameSync,
  writeFileSync,
  existsSync,
  readFileSync,
} from "node:fs";
import { loadavg } from "node:os";
import { join } from "node:path";
import { readProbeImage, startProbeServer, type ProbeBeat } from "../e2e/_electron/browser-probe";

const need = (key: string) => {
  const value = process.env[key];
  if (!value) throw new Error(key + " is required.");
  return value;
};
const executable = need("GATE_APP");
const runtime = need("GATE_RUNTIME");
const driver = need("GATE_ACPMOCK");
const native = need("GATE_NATIVE");
const dist = need("GATE_DIST");
const out = need("GATE_OUT");
// This variant keeps the web shell that the runtime contains.
const original = process.env.GATE_VARIANT === "released-shell";
const rows = new Set((process.env.GATE_ROWS || "G1,G2,G3,G4,G5,G6").split(","));
mkdirSync(join(out, "shots"), { recursive: true });
mkdirSync(join(dist, "gate"), { recursive: true });

const report: Record<string, unknown> = {
  variant: process.env.GATE_VARIANT,
  started: new Date().toISOString(),
};
const save = () => writeFileSync(join(out, "report.json"), JSON.stringify(report, null, 1));
const log = (...parts: unknown[]) => console.log(new Date().toISOString().slice(11, 23), ...parts);
const sleep = (ms: number) => new Promise(done => setTimeout(done, ms));
async function until<T>(
  what: string,
  read: () => T | undefined | false | null | Promise<T | undefined | false | null>,
  ms = 20_000
): Promise<T> {
  const end = Date.now() + ms;
  for (;;) {
    const value = await read();
    if (value) return value;
    if (Date.now() > end) throw new Error("Timeout: " + what);
    await sleep(25);
  }
}
async function run(
  argv: string[],
  env: Record<string, string | undefined> = process.env,
  ms = 60_000
) {
  const child = Bun.spawn(argv, { env, stdout: "pipe", stderr: "pipe", stdin: "ignore" });
  const timer = setTimeout(() => child.kill(), ms);
  const [stdout, stderr, code] = await Promise.all([
    new Response(child.stdout).text(),
    new Response(child.stderr).text(),
    child.exited,
  ]);
  clearTimeout(timer);
  return { stdout, stderr, code };
}

const home = mkdtempSync("/tmp/cg-");
const project = join(home, "project");
mkdirSync(join(home, "agents", "gate"), { recursive: true });
mkdirSync(project);
const port = 20_000 + (process.pid % 9_000);
writeFileSync(
  join(home, "config.toml"),
  `[app]
update_check = false

[http]
host = "127.0.0.1"
port = ${port}

[providers.acpmock]
command = "${driver}"
display_name = "ACP Mock"
harness = "acp"
auth_mode = "none"
none_security = "local_transport"
`
);
writeFileSync(
  join(home, "agents", "gate", "AGENT.md"),
  `---
name: gate
provider: acpmock
command: '${driver} --fixture ${join(import.meta.dir, "fixture.json")} --agent gate --diagnostics ${join(out, "acpmock.jsonl")} --provider acpmock'
permissions: approve-all
---

You hold a turn for the browser gate.
`
);
const environment: Record<string, string> = {
  ...Object.fromEntries(
    Object.entries(process.env).filter((entry): entry is [string, string] => !!entry[1])
  ),
  COMPOZY_HOME: home,
  ...(original ? {} : { COMPOZY_WEB_DIST_DIR: dist }),
};
async function cli(args: string[], agent = false, ms?: number): Promise<any> {
  const env = agent
    ? { ...environment, COMPOZY_SESSION_ID: worker, COMPOZY_AGENT: "gate" }
    : environment;
  const result = await run([runtime, ...args, "-o", "json"], env, ms);
  if (result.code !== 0)
    throw new Error(
      `${args.slice(0, 3).join(" ")}: ${(result.stderr || result.stdout).slice(0, 500)}`
    );
  try {
    return JSON.parse(result.stdout);
  } catch {
    return result.stdout;
  }
}
/**
 * Calls the browser API of the daemon. The CLI of v0.8.14 refuses the User scope to an agent of
 * that scope, so the rows of the original shell use the route that the CLI would call.
 */
async function api(method: string, path: string, body?: object, agent = true): Promise<any> {
  const reply = await fetch("http://daemon" + path, {
    method,
    unix: join(home, "daemon.sock"),
    headers: {
      ...(body ? { "Content-Type": "application/json" } : {}),
      ...(agent ? { "X-Compozy-Session-ID": worker, "X-Compozy-Agent": "gate" } : {}),
    },
    ...(body ? { body: JSON.stringify(body) } : {}),
  } as RequestInit);
  const text = await reply.text();
  if (!reply.ok) throw new Error(`${method} ${path} ${reply.status} ${text.slice(0, 400)}`);
  return JSON.parse(text);
}
const browser = (args: string[], ms?: number) => {
  if (!original) return cli(["browser", ...args, "--workspace", workspace], true, ms);
  if (args[0] === "status") return api("GET", "/api/browser/engine?workspace_id=%40user");
  if (args[0] !== "act") throw new Error("No route for " + args[0]);
  const body: Record<string, string> = {};
  for (let i = 2; i < args.length; i += 2) body[args[i]!.slice(2)] = args[i + 1]!;
  return api("POST", `/api/workspaces/@user/browsers/${args[1]}/act`, body);
};

let seq = Date.now();
const probe = await startProbeServer();
function send(op: string, extra: object = {}): number {
  const id = ++seq;
  writeFileSync(join(dist, "gate", "cmd.tmp"), JSON.stringify({ seq: id, op, ...extra }));
  renameSync(join(dist, "gate", "cmd.tmp"), join(dist, "gate", "cmd.json"));
  return id;
}
const shell = async (op: string, extra: object = {}, ms = 15_000): Promise<any> => {
  const id = send(op, extra);
  return await until("shell " + op, () => probe.shell(id), ms);
};
const osa = async (script: string) => {
  const result = await run(["osascript", "-e", script], process.env, 90_000);
  return result.code === 0 ? result.stdout.trim() : "ERROR " + result.stderr.trim();
};
let shots = 0;
const shot = async (label: string) => {
  await run([
    "screencapture",
    "-x",
    join(out, "shots", `${String(++shots).padStart(2, "0")}-${label}.png`),
  ]);
};
const front = async () => {
  const asn = (await run(["lsappinfo", "front"])).stdout.trim();
  return (await run(["lsappinfo", "info", "-only", "name", asn])).stdout.trim();
};
const watcherFile = join(out, "activations.jsonl");
Bun.spawn([native, "watch"], { stdout: openSync(watcherFile, "a"), stderr: "ignore" });
const activations = (from: number, to: number) =>
  readFileSync(watcherFile, "utf8")
    .split("\n")
    .filter(Boolean)
    .map(line => JSON.parse(line) as { at: number; app: string; pid: number })
    .filter(event => event.at >= from && event.at <= to);
const quantiles = (values: number[]) => {
  const sorted = values.toSorted((a, b) => a - b);
  const at = (q: number) =>
    sorted.length
      ? Math.round(sorted[Math.min(sorted.length - 1, Math.floor(q * sorted.length))]! * 10) / 10
      : null;
  return { n: sorted.length, p50: at(0.5), p95: at(0.95), p99: at(0.99), max: at(1) };
};
async function processes() {
  const table = (await run(["ps", "-axo", "pid=,ppid=,rss=,time=,comm="])).stdout
    .split("\n")
    .map(line => /^\s*(\d+)\s+(\d+)\s+(\d+)\s+(\S+)\s+(.*)$/.exec(line))
    .filter(match => !!match)
    .map(match => {
      const time = match[4]!
        .split(/[:-]/)
        .map(Number)
        .reduce((total, part) => total * 60 + part, 0);
      return { pid: +match[1]!, ppid: +match[2]!, rss: +match[3]!, time, comm: match[5]! };
    });
  const ids = new Set([app!.pid]);
  for (let grew = true; grew;) {
    grew = false;
    for (const row of table) if (ids.has(row.ppid) && !ids.has(row.pid)) grew = !!ids.add(row.pid);
  }
  const own = table.filter(row => ids.has(row.pid));
  return {
    count: own.length,
    renderers: own.filter(row => row.comm.includes("Renderer")).length,
    rssMB: Math.round(own.reduce((total, row) => total + row.rss, 0) / 1024),
    cpuSeconds: own.reduce((total, row) => total + row.time, 0),
    byProcess: Object.fromEntries(
      own.map(row => [`${row.comm.split("/").at(-1)} ${row.pid}`, row.time])
    ) as Record<string, number>,
  };
}
type Processes = Awaited<ReturnType<typeof processes>>;
/** CPU percent of each app process that used more than 1%. */
const busy = (before: Processes, after: Processes, ms: number) =>
  Object.fromEntries(
    Object.entries(after.byProcess)
      .map(([name, time]) => [
        name,
        Math.round(((time - (before.byProcess[name] ?? 0)) / (ms / 1000)) * 100),
      ])
      .filter(([, percent]) => (percent as number) > 1)
  );
const usage = async (ms: number) => {
  const before = await processes();
  const start = Date.now();
  await sleep(ms);
  const after = await processes();
  return {
    ...after,
    cpuPercent: Math.round(
      ((after.cpuSeconds - before.cpuSeconds) / ((Date.now() - start) / 1000)) * 100
    ),
    byProcess: busy(before, after, Date.now() - start),
  };
};
const brief = (beat: ProbeBeat | undefined) =>
  beat && {
    visibility: beat.visibility,
    focused: beat.focused,
    width: beat.width,
    height: beat.height,
    value: beat.value,
    clicks: beat.clicks,
    enters: beat.enters,
    answers: beat.answers,
    document: beat.document,
  };
const rate = async (name: string, ms = 5_000) => {
  const from = probe.latest(name)!;
  await sleep(ms);
  const to = probe.latest(name)!;
  const seconds = (to.receivedAt - from.receivedAt) / 1000 || 1;
  return {
    framesPerSecond: Math.round(((to.frames - from.frames) / seconds) * 10) / 10,
    timersPerSecond: Math.round(((to.timers - from.timers) / seconds) * 10) / 10,
    ...brief(to),
  };
};
async function row(name: string, work: () => Promise<unknown>) {
  if (!rows.has(name.split(" ")[0]!)) return;
  log("row", name);
  const start = Date.now();
  try {
    report[name] = await work();
  } catch (error) {
    report[name] = { error: String(error).slice(0, 900) };
    await shot("error-" + name.replace(/\W+/g, "-")).catch(() => undefined);
  }
  // The log is public. The results stay in the report.
  log(name, `${Date.now() - start} ms`);
  save();
}

let app: ReturnType<typeof Bun.spawn> | undefined;
let workspace = "";
let worker = "";
let operator = "";
const tabs: { id: string; name: string }[] = [];
/** The steps of the page host after `start`, from the output of the app. */
const timeline = (id: string, start: number) =>
  readFileSync(join(out, "app.err"), "utf8")
    .split("\n")
    .map(line => new RegExp(`^gate: ${id} (.+) (\\d+)$`).exec(line))
    .filter(match => !!match)
    .map(match => [match[1]!, Number(match[2]) - start] as const);
async function open(name: string, options?: { hostile?: boolean }) {
  const start = Date.now();
  const opened = await browser(["open", probe.url(name, options), "--runtime", "desktop"]);
  const returned = Date.now();
  const id: string = opened.tab_id ?? opened.tab?.tab_id ?? opened.id;
  if (!id) throw new Error("open returned " + JSON.stringify(opened).slice(0, 400));
  tabs.push({ id, name });
  const first = await until("first beat of " + name, () => probe.beats(name)[0], 15_000);
  return {
    id,
    commandMs: returned - start,
    firstBeatMs: first.receivedAt - start,
    timeline: timeline(id, start),
    runtime: opened.runtime ?? opened.tab?.runtime,
    reason: opened.runtime_reason,
  };
}
const type = (text: string, interval: number) =>
  osa(`tell application "System Events"
repeat with c in characters of "${text}"
keystroke c
delay ${interval}
end repeat
end tell`);
const phrase = (length: number) =>
  "abcdefghij klmnopqrs tuvwxyz ".repeat(20).slice(0, length).replace(/ $/, "z");
async function typed(length: number, interval = 0.03) {
  await osa(
    `tell application "System Events" to set frontmost of (first process whose unix id is ${app!.pid}) to true`
  );
  await shell("focus");
  await sleep(300);
  await osa(`tell application "System Events" to keystroke "a" using command down`);
  await osa(`tell application "System Events" to key code 51`);
  await sleep(300);
  const before = await shell("reset");
  const load = await processes();
  const start = Date.now();
  const text = phrase(length);
  const osascript = await type(text, interval);
  const end = Date.now();
  const cpu = busy(load, await processes(), end - start);
  await sleep(500);
  const after = await shell("collect");
  const value: string = after.composer ?? "";
  return {
    osascript: osascript.slice(0, 200),
    startedEmpty: before.composer === "",
    inComposer: before.inComposer,
    sent: text.length,
    received: value.length,
    keydowns: after.keys,
    exact: value === text,
    ...(value === text
      ? {}
      : { tail: value.slice(-80), agentWords: value.split("agent").length - 1 }),
    lost: text.length - value.length,
    ms: end - start,
    focusEvents: after.events,
    activations: activations(start, end),
    latencyMs: quantiles(after.latencies),
    longTasks: after.longTasks,
    cpu,
    loadavg: loadavg()[0],
  };
}

/** Reads or changes the window layout of one workspace. */
async function layout(scope: string, path: string, body?: object): Promise<any> {
  const reply = await fetch(`http://daemon/api/workspaces/${scope}/window-manager${path}`, {
    unix: join(home, "daemon.sock"),
    ...(body
      ? {
          method: "POST",
          body: JSON.stringify(body),
          headers: { "Content-Type": "application/json" },
        }
      : {}),
  } as RequestInit);
  const text = await reply.text();
  if (!reply.ok) throw new Error(`layout${path} ${reply.status} ${text.slice(0, 400)}`);
  return JSON.parse(text);
}

/** Puts the operator session and the page side by side. */
async function split(id: string) {
  const seen: unknown[] = [];
  for (const scope of new Set(["global", workspace])) {
    const read = await layout(scope, "").catch(error => ({ error: String(error) }) as any);
    const snapshot = read.snapshot ?? read;
    const windows: any[] = Object.values(snapshot.windows ?? {});
    seen.push({ scope, windows });
    const page = windows.findLast(
      entry => entry.app === "browser" && JSON.stringify(entry).includes(id)
    );
    const session = windows.findLast(
      entry => entry.app === "session" && entry.desktop_id === page?.desktop_id
    );
    if (!page || !session) continue;
    return await layout(scope, "/commands", {
      workspace_id: scope,
      command_id: "layout.arrange",
      expected_revision: snapshot.revision,
      actor: { kind: "user", id: "gate" },
      origin: "gate",
      payload: {
        desktop_id: page.desktop_id,
        window_ids: [session.id, page.id],
        arrangement: "horizontal",
      },
    });
  }
  throw new Error("windows " + JSON.stringify(seen).slice(0, 700));
}

const press = (keys: string) => osa(`tell application "System Events" to ${keys}`);
const clipboard = async () => (await run(["pbpaste"])).stdout;

/** Reads the text of the control that has the keyboard, as a person can. */
async function copyAll() {
  await run(["bash", "-c", "printf nothing-copied | pbcopy"]);
  await press(`keystroke "a" using command down`);
  await press(`keystroke "c" using command down`);
  await sleep(400);
  const text = await clipboard();
  await press("key code 124");
  return text;
}
const promptRequests = () =>
  readFileSync(join(home, "logs", "compozy.log"), "utf8")
    .split("\n")
    .filter(
      line =>
        line.includes('"httpapi: request"') &&
        line.includes('"POST"') &&
        line.includes("/sessions/:session_id/prompt")
    ).length;

/** Agent input against the released app with its own web shell. No code of the gate runs in it. */
async function originalShell() {
  await row("shell identity", async () => {
    const other = mkdtempSync("/tmp/cr-");
    const at = port + 1;
    writeFileSync(join(other, "config.toml"), `[http]\nhost = "127.0.0.1"\nport = ${at}\n`);
    const env = { ...environment, COMPOZY_HOME: other };
    const start = run([need("GATE_RELEASED_RUNTIME"), "daemon", "start"], env, 60_000);
    const index = async (from: number) => {
      const reply = await fetch(`http://127.0.0.1:${from}/`, { headers: { Accept: "text/html" } });
      return { status: reply.status, text: await reply.text() };
    };
    const released = await until("released index", () => index(at).catch(() => undefined), 60_000);
    const used = await index(port);
    await start;
    await run([need("GATE_RELEASED_RUNTIME"), "daemon", "stop"], env, 30_000);
    return {
      status: [released.status, used.status],
      same: released.text === used.text,
      scripts: [released.text, used.text].map(text => /assets\/index-[\w-]+\.js/.exec(text)?.[0]),
    };
  });
  const origin = (
    await osa(
      `tell application "System Events" to get position of window 1 of (first process whose unix id is ${app!.pid})`
    )
  )
    .split(",")
    .map(Number);
  report.windowOrigin = origin;
  const click = async (x: number, y: number) =>
    (await run([native, "click", String(x), String(y)])).stdout.trim();

  await cli(["app", "open", `/browser?workspace=${workspace}`]);
  await sleep(5_000);
  await press(`keystroke "l" using command down`);
  await sleep(500);
  await type(probe.url("beside"), 0.03);
  await sleep(500);
  await shot("address");
  await press("key code 36");
  await until("page of the operator", () => probe.beats("beside")[0], 20_000);
  await sleep(2_000);
  await shot("page");
  const listed = await api("GET", "/api/workspaces/@user/browsers", undefined, false);
  report.listed = listed;
  const tab = (Array.isArray(listed) ? listed : (listed.tabs ?? listed.items)).find((entry: any) =>
    String(entry.url).includes("/page/beside")
  );
  const id: string = tab.tab_id;

  const deliverAt = async (label: string, x: number, y: number) => {
    await shot(label + "-start");
    const clicked = await click(x, y);
    await sleep(400);
    await press(`keystroke "a" using command down`);
    await press("key code 51");
    const mine = "operator" + (Date.now() % 1e4);
    await type(mine, 0.03);
    await sleep(400);
    const before = await copyAll();
    await shot(label + "-typed");
    const page = probe.latest("beside")!;
    const prompts = promptRequests();
    const word = "agent" + (Date.now() % 1e5);
    const results: Record<string, unknown> = {};
    const act = async (name: string, args: string[]) => {
      results[name] = await browser(["act", id, ...args]).then(
        () => "ok",
        error => String(error).slice(0, 300)
      );
      await sleep(900);
      const beat = probe.latest("beside")!;
      results[name + " effect"] = {
        clicks: beat.clicks - page.clicks,
        typed: beat.value.includes(word),
        enters: beat.enters - page.enters,
        prompts: promptRequests() - prompts,
        pageHasFocus: beat.focused,
        pageVisibility: beat.visibility,
      };
    };
    await act("click", ["--action", "click", "--selector", "#press"]);
    await act("type", ["--action", "type", "--selector", "#field", "--text", word]);
    await shot(label + "-agent-typed");
    const after = await copyAll();
    await act("enter", ["--action", "press", "--selector", "#field", "--key", "Enter"]);
    await sleep(1_000);
    await shot(label + "-enter");
    const beat = probe.latest("beside")!;
    return {
      clicked,
      // False here makes the rest of this result invalid.
      composerHadKeyboard: before === mine,
      composerBefore: before.slice(0, 200),
      composerAfter: after.slice(0, 200),
      composerGotAgentText: after.includes(mine) && after.includes(word),
      results,
      page: brief(beat),
      prompts: promptRequests() - prompts,
      history: JSON.stringify(
        await cli(["session", "history", operator]).catch(error => String(error))
      ).slice(0, 1_500),
      wordInHistory: JSON.stringify(
        await cli(["session", "history", operator]).catch(error => String(error))
      ).includes(word),
      front: await front(),
    };
  };
  for (const round of [1, 2])
    await row("background tab " + round, async () => {
      // The first tab of the strip is the session.
      if (round === 1) await click(origin[0]! + 127, origin[1]! + 72);
      await sleep(1_500);
      return deliverAt("background-" + round, origin[0]! + 700, origin[1]! + 606);
    });
  for (const round of [1, 2])
    await row("visible beside " + round, async () => {
      if (round === 1) await split(id);
      await sleep(2_500);
      return deliverAt("beside-" + round, origin[0]! + 200, origin[1]! + 573);
    });
  // The same input while another app has the keyboard. The first click sets the last focus in CompozyOS.
  const away = async (label: string, x: number, y: number) => {
    const clicked = await click(x, y);
    await sleep(600);
    const other = Bun.spawn([native, "front"], { stdout: "ignore", stderr: "ignore" });
    try {
      await sleep(2_500);
      const frontApp = await front();
      const start = Date.now();
      const page = probe.latest("beside")!;
      const prompts = promptRequests();
      const word = "away" + (Date.now() % 1e5);
      const effects: Record<string, unknown> = {};
      for (const [name, args] of [
        ["click", ["--action", "click", "--selector", "#press"]],
        ["type", ["--action", "type", "--selector", "#field", "--text", word]],
        ["enter", ["--action", "press", "--selector", "#field", "--key", "Enter"]],
      ] as const) {
        const result = await browser(["act", id, ...args]).then(
          () => "ok",
          error => String(error).slice(0, 300)
        );
        await sleep(1_200);
        const beat = probe.latest("beside")!;
        effects[name] = {
          result,
          clicks: beat.clicks - page.clicks,
          typed: beat.value.includes(word),
          enters: beat.enters - page.enters,
          prompts: promptRequests() - prompts,
          pageHasFocus: beat.focused,
          pageVisibility: beat.visibility,
        };
      }
      await shot(label + "-end");
      return {
        clicked,
        frontBefore: frontApp,
        frontAfter: await front(),
        activations: activations(start, Date.now()),
        pageHadFocus: page.focused,
        effects,
      };
    } finally {
      other.kill();
      await osa(
        `tell application "System Events" to set frontmost of (first process whose unix id is ${app!.pid}) to true`
      );
      await sleep(1_500);
      await shot(label + "-back");
    }
  };
  for (const round of [1, 2]) {
    await row("other app in front, composer last " + round, () =>
      away("away-composer-" + round, origin[0]! + 200, origin[1]! + 573)
    );
    await row("other app in front, page last " + round, () =>
      away("away-page-" + round, origin[0]! + 800, origin[1]! + 500)
    );
  }
}

/** One agent click, type and fill, with the effect on the page and on the shell. */
async function deliver(name: string, id: string, before: () => Promise<unknown>) {
  await before();
  await shell("reset");
  const start = await shell("collect");
  const page = probe.latest(name)!;
  const others = () =>
    tabs
      .filter(tab => tab.name !== name)
      .map(tab => ({ name: tab.name, beat: probe.latest(tab.name) }))
      .map(tab => `${tab.name}:${tab.beat?.clicks}/${tab.beat?.enters}/${tab.beat?.value.length}`)
      .join(" ");
  const othersBefore = others();
  const word = "agent" + (Date.now() % 1e5);
  const results: string[] = [];
  for (const args of [
    ["--action", "click", "--selector", "#press"],
    ["--action", "type", "--selector", "#field", "--text", word],
    ["--action", "press", "--selector", "#field", "--key", "Enter"],
  ])
    results.push(
      await browser(["act", id, ...args]).then(
        () => "ok",
        error => String(error).slice(0, 200)
      )
    );
  await sleep(700);
  const end = await shell("collect");
  const after = probe.latest(name)!;
  const found = await shell("find", { text: word });
  const address = end.browserShown ? await shell("address") : undefined;
  return {
    results,
    page: {
      clicks: after.clicks - page.clicks,
      typed: after.value.includes(word),
      enters: after.enters - page.enters,
    },
    otherPagesChanged: othersBefore === others() ? false : [othersBefore, others()],
    shell: {
      textInDocument: found.found,
      wasInComposer: start.inComposer,
      inComposer: end.inComposer,
      active: end.active,
      composerGotText: (end.composer ?? "").includes("agent"),
      addressGotText: address ? String(address.address).includes("agent") : null,
      href: end.href,
      events: end.events,
    },
  };
}

async function usable(name: string, id: string) {
  const captures: unknown[] = [];
  for (let i = 0; i < 5; i++) {
    const nonce = 1 + Math.floor(Math.random() * 254);
    probe.paint(name, nonce);
    const painted = await until("nonce", () => probe.latest(name)!.nonce === nonce, 5_000).catch(
      () => false
    );
    const start = Date.now();
    try {
      const shotResult = await browser(["screenshot", id]);
      const end = Date.now();
      const file = join(out, "shots", `page-${id}-${start}.png`);
      const artifact = await run(
        [runtime, "browser", "artifact", "get", shotResult.artifact_id, "--out", file],
        { ...environment, COMPOZY_SESSION_ID: worker, COMPOZY_AGENT: "gate" }
      );
      if (artifact.code !== 0) throw new Error(artifact.stderr);
      const image = readProbeImage(readFileSync(file), start);
      captures.push({
        painted,
        ms: end - start,
        nonceMatches: image.nonce === nonce,
        ageMs: image.ageMs,
        current: image.nonce === nonce && image.ageMs <= 500,
      });
    } catch (error) {
      captures.push({ painted, ms: Date.now() - start, error: String(error).slice(0, 300) });
    }
  }
  const step = async (work: () => Promise<unknown>) => {
    const start = Date.now();
    try {
      const value = await work();
      return { ok: value !== false, ms: Date.now() - start };
    } catch (error) {
      return { ok: false, ms: Date.now() - start, error: String(error).slice(0, 300) };
    }
  };
  const clicks = probe.latest(name)!.clicks;
  const text = "t" + (Date.now() % 1e6);
  return {
    rate: await rate(name, 3_000),
    captures,
    click: await step(async () => {
      await browser(["act", id, "--action", "click", "--selector", "#press"]);
      await until("click", () => probe.latest(name)!.clicks === clicks + 1, 3_000);
    }),
    type: await step(async () => {
      await browser(["act", id, "--action", "type", "--selector", "#field", "--text", text]);
      await until("type", () => probe.latest(name)!.value.includes(text), 3_000);
    }),
    press: await step(async () => {
      const enters = probe.latest(name)!.enters;
      await browser(["act", id, "--action", "press", "--selector", "#field", "--key", "Enter"]);
      await until("press", () => probe.latest(name)!.enters > enters, 3_000);
    }),
    wait: await step(() =>
      browser(["wait", id, "--text", `clicks:${clicks + 1}`, "--timeout-ms", "5000"])
    ),
    snapshot: await step(async () =>
      JSON.stringify(await browser(["snapshot", id])).includes(`clicks:${clicks + 1}`)
    ),
  };
}

try {
  log("home", home, "port", port);
  const daemon = Bun.spawn([runtime, "daemon", "start"], {
    env: environment,
    stdout: "inherit",
    stderr: "inherit",
  });
  await Promise.race([daemon.exited, sleep(60_000)]);
  await until("daemon socket", () => existsSync(join(home, "daemon.sock")), 60_000);
  const complete = await fetch("http://daemon/api/onboarding/complete", {
    method: "POST",
    unix: join(home, "daemon.sock"),
  } as RequestInit);
  log("onboarding", complete.status);
  await cli(["workspace", "add", project, "--name", "gate"]);
  workspace = (await cli(["workspace", "list"])).find(
    (entry: any) =>
      (entry.root_dir ?? entry.path ?? "").includes("project") || entry.name === "gate"
  ).id;
  // The original shell opens pages in the User scope, so its sessions belong to that scope too.
  const scope = original ? ["--user"] : ["--workspace", workspace];
  if (original) workspace = "@user";
  worker = (await cli(["session", "new", "--agent", "gate", "--name", "worker", ...scope])).id;
  operator = (await cli(["session", "new", "--agent", "gate", "--name", "operator", ...scope])).id;
  Bun.spawn([runtime, "session", "prompt", worker, "hold turn"], {
    env: environment,
    stdout: openSync(join(out, "hold.log"), "a"),
    stderr: openSync(join(out, "hold.err"), "a"),
  });
  log("workspace", workspace, "worker", worker, "operator", operator);

  const launch = async (extra: Record<string, string> = {}) => {
    app = Bun.spawn([executable, ...(process.env.GATE_ARGS?.split(" ") ?? [])], {
      env: { ...environment, COMPOZY_GATE_PROBE: probe.origin, ...extra },
      stdout: openSync(join(out, "app.log"), "a"),
      stderr: openSync(join(out, "app.err"), "a"),
    });
    await until(
      "app control",
      () => existsSync(join(home, "app.sock")) || existsSync(join(home, "app.json")),
      90_000
    );
    await until(
      "app window",
      async () => {
        const count = await osa(
          `tell application "System Events" to count windows of (first process whose unix id is ${app!.pid})`
        );
        return Number(count) > 0;
      },
      60_000
    );
  };
  const relay = () =>
    until(
      "desktop relay",
      async () => (await browser(["status"]).catch(() => undefined))?.desktop_bridge,
      60_000
    );
  if (rows.has("G1c")) {
    // The first page after a cold start of the app, hidden and visible, on one runner.
    const attempts: Record<string, unknown>[] = [];
    report["G1c"] = attempts;
    for (const [index, mode] of [
      "visible",
      "hidden",
      "hidden",
      "visible",
      "visible",
      "hidden",
    ].entries()) {
      const name = `cold-${index}-${mode}`;
      const attempt: Record<string, unknown> = { mode };
      attempts.push(attempt);
      try {
        const start = Date.now();
        await launch(mode === "visible" ? { COMPOZY_GATE_FIRST: "visible" } : {});
        attempt.launchMs = Date.now() - start;
        await sleep(3_000);
        await cli(["app", "open", `/session/${operator}?workspace=${workspace}`]);
        await sleep(4_000);
        await relay();
        attempt.loadavg = loadavg()[0];
        attempt.first = await open(name);
        attempt.rate = await rate(name, 3_000);
        await shot(name);
        attempt.second = await open(name + "-second");
      } catch (error) {
        attempt.error = String(error).slice(0, 600);
        await shot(name + "-error");
      }
      save();
      for (const tab of tabs.splice(0))
        await browser(["close", tab.id]).catch(error => (attempt.close = String(error)));
      app!.kill();
      await app!.exited;
      await sleep(2_000);
    }
    throw new Error("The cold start rows are complete.");
  }

  const launched = Date.now();
  await launch();
  await sleep(3_000);
  report.launch = { ms: Date.now() - launched, front: await front() };
  await shot("launched");
  await cli(["app", "open", `/session/${operator}?workspace=${workspace}`]);
  await sleep(4_000);
  await shot("session");
  report.environment = {
    macos: (await run(["sw_vers", "-productVersion"])).stdout.trim(),
    cpu: (
      await run(["sysctl", "-n", "machdep.cpu.brand_string", "hw.ncpu", "hw.memsize"])
    ).stdout.trim(),
    accessibility: await osa(
      `tell application "System Events" to count windows of (first process whose unix id is ${app.pid})`
    ),
    daemon: await cli(["status"]).catch(error => String(error)),
  };
  save();

  if (original) {
    for (const name of ["shell", "background", "visible", "other"]) rows.add(name);
    await until(
      "desktop relay",
      async () => {
        const status = await browser(["status"]).catch(error => String(error));
        report.relay = status;
        return status?.desktop_bridge;
      },
      60_000
    );
    await originalShell();
    throw new Error("The original shell rows are complete.");
  }

  await row("G6 pages=0", async () => {
    // The shell can report only through a guest, so this row returns its result after G1.
    await sleep(500);
    return { usage: await usage(5_000) };
  });

  await relay();
  report["G1"] = { error: "not run" };
  rows.add("G1");
  await row("G1", async () => {
    const attach = [await open("channel"), await open("main")];
    const settled = await shell("state");
    const early = await rate("main");
    await sleep(5_000);
    return { attach, shell: settled, early, settled: await rate("main") };
  });
  const main = tabs.find(tab => tab.name === "main")!;
  await shot("g1");
  if (!(await shell("state")).inComposer) {
    const state = await shell("focus");
    log("composer", state.inComposer, state.href, state.windows);
  }

  await row("G3 input", async () => ({
    composerFocused: await deliver("main", main.id, () => shell("focus")),
    nothingFocused: await deliver("main", main.id, () => shell("blur")),
  }));
  await shot("g3-input");
  await row("G3 baseline", () => typed(500));
  const together = async (name: string, id: string) => {
    let working = true;
    let actions = 0;
    const errors: string[] = [];
    const before = probe.latest(name)!;
    const agent = (async () => {
      while (working) {
        for (const args of [
          ["--action", "click", "--selector", "#press"],
          ["--action", "type", "--selector", "#field", "--text", "agent"],
        ]) {
          try {
            await browser(["act", id, ...args]);
            actions++;
          } catch (error) {
            errors.push(String(error).slice(0, 200));
          }
        }
      }
    })();
    await sleep(500);
    const operatorResult = await typed(500);
    working = false;
    await agent;
    await sleep(500);
    const after = probe.latest(name)!;
    return {
      operator: operatorResult,
      agent: {
        actions,
        errors: errors.slice(0, 3),
        errorCount: errors.length,
        clicks: after.clicks - before.clicks,
        typed: after.value.length - before.value.length,
        // Operator keys in the page are a failure in the other direction.
        foreign: after.value.replaceAll("agent", "").slice(-80),
      },
    };
  };
  await row("G3", () => together("main", main.id));
  await shot("g3");
  await row("G3 second", () => together("main", main.id));
  await row("G3 other app in front", async () => {
    const file = join(out, "front.jsonl");
    const other = Bun.spawn([native, "front"], { stdout: openSync(file, "a"), stderr: "ignore" });
    await sleep(2_500);
    const start = Date.now();
    const text = phrase(100);
    const typing = type(text, 0.05);
    const results: unknown[] = [];
    for (let i = 0; i < 5; i++) {
      await browser(["act", main.id, "--action", "click", "--selector", "#press"]).catch(error =>
        results.push(String(error).slice(0, 200))
      );
      await browser([
        "act",
        main.id,
        "--action",
        "type",
        "--selector",
        "#field",
        "--text",
        "x",
      ]).catch(error => results.push(String(error).slice(0, 200)));
    }
    const extra = await open("while-away").catch(error => ({ error: String(error).slice(0, 300) }));
    const osascript = await typing;
    await sleep(1_200);
    const result = {
      osascript: osascript.slice(0, 200),
      sent: text.length,
      last: readFileSync(file, "utf8").trim().split("\n").at(-1),
      errors: results,
      opened: extra,
      activations: activations(start, Date.now()),
      front: await front(),
    };
    other.kill();
    return result;
  });
  await osa(
    `tell application "System Events" to set frontmost of (first process whose unix id is ${app.pid}) to true`
  );

  await row("G5", async () => {
    const page = await open("g5");
    const steps: Record<string, unknown>[] = [];
    report["G5 steps"] = steps;
    const record = async (label: string) => {
      const state = await shell("state");
      steps.push({
        label,
        page: brief(probe.latest("g5")),
        guest: state.guests.find((entry: any) => entry.id === page.id),
        shown: state.browserShown,
        inComposer: state.inComposer,
        windows: state.windows,
        viewport: state.viewport,
        rate: await rate("g5", 3_000),
      });
      save();
      await shot("g5-" + label);
    };
    await record("hidden");
    for (const cycle of [1, 2]) {
      const start = Date.now();
      await shell("go", { path: `/browser/${page.id}?workspace=${workspace}` });
      await until("shown", async () => (await shell("state")).browserShown > 0, 8_000).catch(
        () => undefined
      );
      steps.push({ shownMs: Date.now() - start });
      await sleep(1_500);
      await record("shown-" + cycle);
      if (cycle === 1)
        steps.push({
          label: "agent input while the page is shown and the address field has focus",
          ...(await deliver("g5", page.id, () => shell("address"))),
        });
      await shell("go", { path: `/session/${operator}?workspace=${workspace}` });
      await sleep(2_000);
      await record("hidden-" + cycle);
      // A page that was shown must still work in the background.
      steps.push({ label: "work after hidden-" + cycle, ...(await usable("g5", page.id)) });
      save();
    }
    return { documents: new Set(probe.beats("g5").map(beat => beat.document)).size };
  });

  await row("G3v", async () => {
    const page = await open("beside");
    await shell("go", { path: `/browser/${page.id}?workspace=${workspace}` });
    await until("shown", async () => (await shell("state")).browserShown > 0, 8_000);
    const arranged = await split(page.id);
    await sleep(1_500);
    await shell("go", { path: `/session/${operator}?workspace=${workspace}` });
    await sleep(1_500);
    const start = await shell("focus");
    if (start.browserShown === 0)
      throw new Error(
        "no split " + JSON.stringify({ arranged, windows: start.windows }).slice(0, 700)
      );
    await shot("g3v-start");
    const input = await deliver("beside", page.id, () => shell("focus"));
    const alone = await typed(500);
    const first = await together("beside", page.id);
    await shot("g3v-first");
    const second = await together("beside", page.id);
    const aloneAfter = await typed(500);
    return {
      shown: start.browserShown,
      windows: start.windows,
      inComposer: start.inComposer,
      rate: await rate("beside", 5_000),
      input,
      alone,
      first,
      second,
      aloneAfter,
    };
  });

  await row("G4", async () => {
    await shell("go", { path: `/session/${operator}?workspace=${workspace}` });
    await sleep(1_500);
    await shell("focus");
    await sleep(300);
    const start = Date.now();
    await shell("reset");
    const opened = await open("hostile", { hostile: true });
    await sleep(3_000);
    const steps: unknown[] = [];
    const act = async (selector: string) => {
      const result = await browser(
        ["act", opened.id, "--action", "click", "--selector", selector],
        20_000
      ).then(
        value => value,
        error => String(error).slice(0, 300)
      );
      await sleep(1_500);
      const state = await shell("state");
      await shot("g4-" + selector.slice(1));
      const typing = await typed(20);
      steps.push({
        selector,
        result,
        // Fewer than 20 keys means that something took the keyboard from the operator.
        keys: typing.keydowns,
        exact: typing.exact,
        inComposer: state.inComposer,
        active: state.active,
        windows: state.windows,
        guests: state.guests.length,
      });
    };
    await act("#popup");
    await act("#blank");
    const id = opened.id;
    const pendingDialog = async (tab: string) => {
      const info = await browser(["get", tab]).catch(error => ({ error: String(error) }) as any);
      return info.error ?? info.pending_dialog ?? info.tab?.pending_dialog ?? null;
    };
    const answer = async (tab: string, dialog: object) => {
      const result = await browser(
        ["act", tab, "--action", "dialog", "--dialog", JSON.stringify(dialog)],
        20_000
      ).then(
        () => "ok",
        error => String(error).slice(0, 300)
      );
      await sleep(1_000);
      return result;
    };
    const dialogs: unknown[] = [];
    report["G4 dialogs"] = dialogs;
    for (const [selector, reply] of [
      ["#alert", { accept: true }],
      ["#confirm", { accept: true }],
      ["#confirm", { accept: false }],
      ["#prompt", { accept: true, prompt_text: "from the agent" }],
      ["#prompt", { accept: false }],
    ] as const) {
      const count = probe.latest("hostile")!.answers.length;
      await act(selector);
      const pending = await pendingDialog(id);
      const result = await answer(id, reply);
      dialogs.push({
        selector,
        reply,
        pending,
        result,
        page: probe.latest("hostile")!.answers.slice(count),
        after: await pendingDialog(id),
      });
      save();
    }
    await act("#unload");
    const leaving = Date.now();
    const navigated = await browser(["navigate", id, probe.url("left")], 20_000).then(
      () => "ok",
      error => String(error).slice(0, 300)
    );
    await sleep(1_500);
    const unloadPending = await pendingDialog(id);
    await shot("g4-beforeunload");
    const unload = {
      navigated,
      ms: Date.now() - leaving,
      pending: unloadPending,
      left: !!probe.latest("left"),
      answer: unloadPending ? await answer(id, { accept: true }) : "no dialog",
      leftAfter: !!probe.latest("left"),
      typing: await typed(20),
    };
    report["G4 beforeunload"] = unload;
    save();
    const after = await shell("collect");
    const page = brief(probe.latest("hostile"));
    const typing = await typed(200);

    // The operator answers the dialog of a page that is on screen.
    const asked = await open("asked");
    await shell("go", { path: `/browser/${asked.id}?workspace=${workspace}` });
    await sleep(3_000);
    const shownDialogs: unknown[] = [];
    report["G4 shown dialogs"] = shownDialogs;
    for (const kind of ["submit", "button"]) {
      const count = probe.latest("asked")!.answers.length;
      const clicked = await browser(
        ["act", asked.id, "--action", "click", "--selector", "#confirm"],
        20_000
      ).then(
        () => "ok",
        error => String(error).slice(0, 300)
      );
      await sleep(2_000);
      const seen = await shell("dialog");
      await shot("g4-shown-" + kind);
      const target = seen.buttons.find((button: any) => button.type === kind);
      const origin = (
        await osa(
          `tell application "System Events" to get position of window 1 of (first process whose unix id is ${app!.pid})`
        )
      )
        .split(",")
        .map(Number);
      if (target)
        await run([
          native,
          "click",
          String(origin[0]! + target.box[0] + target.box[2] / 2),
          String(origin[1]! + target.box[1] + target.box[3] / 2),
        ]);
      await sleep(2_500);
      const done = await shell("dialog");
      await shot("g4-shown-" + kind + "-answered");
      shownDialogs.push({
        kind,
        clicked,
        dialog: { open: seen.open, hasFocus: seen.hasFocus, text: seen.text, target },
        stillOpen: done.open,
        stillText: done.text,
        page: probe.latest("asked")!.answers.slice(count),
        pending: await pendingDialog(asked.id),
        rate: await rate("asked", 2_000),
      });
      save();
      if (done.open) await answer(asked.id, { accept: false });
    }
    await shell("go", { path: `/session/${operator}?workspace=${workspace}` });
    await sleep(1_500);
    const native_ = await open("native");
    const last = opened.id;
    opened.id = native_.id;
    await act("#select");
    await act("#print");
    opened.id = last;
    return {
      opened,
      steps,
      focusEvents: after.events,
      inComposer: after.inComposer,
      page,
      activations: activations(start, Date.now()),
      typing,
    };
  });

  const states: [string, () => Promise<unknown>, () => Promise<unknown>][] = [
    ["visible", async () => undefined, async () => undefined],
    (() => {
      let cover: ReturnType<typeof Bun.spawn> | undefined;
      return [
        "covered",
        async () =>
          (cover = Bun.spawn([native, "cover"], { stdout: "ignore", stderr: "ignore" })).pid,
        async () => cover?.kill(),
      ] as [string, () => Promise<unknown>, () => Promise<unknown>];
    })(),
    [
      "minimized",
      () =>
        osa(
          `tell application "System Events" to set value of attribute "AXMinimized" of window 1 of (first process whose unix id is ${app!.pid}) to true`
        ),
      () =>
        osa(
          `tell application "System Events" to set value of attribute "AXMinimized" of window 1 of (first process whose unix id is ${app!.pid}) to false`
        ),
    ],
    [
      "app-hidden",
      () =>
        osa(
          `tell application "System Events" to set visible of (first process whose unix id is ${app!.pid}) to false`
        ),
      () =>
        osa(
          `tell application "System Events" to set visible of (first process whose unix id is ${app!.pid}) to true`
        ),
    ],
  ];
  for (const [label, enter, leave] of states)
    await row("G2 " + label, async () => {
      const page = await open("g2-" + label);
      await sleep(1_000);
      const entered = await enter();
      await sleep(5_000);
      await shot("g2-" + label);
      const state = await shell("state", {}, 20_000).catch(error => ({ error: String(error) }));
      const minimized = await osa(
        `tell application "System Events" to get value of attribute "AXMinimized" of window 1 of (first process whose unix id is ${app!.pid})`
      );
      const result = await usable("g2-" + label, page.id);
      const attach = await open("attach-" + label).catch(error => ({
        error: String(error).slice(0, 300),
      }));
      const left = await leave();
      await sleep(2_000);
      return {
        entered,
        shellVisibility: (state as any).visibility ?? state,
        minimized,
        ...result,
        attachInThisState: attach,
        left,
      };
    });

  await row("G6 pages", async () => {
    for (const tab of tabs.splice(0))
      if (tab.name !== "channel")
        await browser(["close", tab.id]).catch(error => log("close", String(error).slice(0, 200)));
    await sleep(2_000);
    const result: Record<string, unknown> = {};
    result.pages1 = { typing: await typed(300), usage: await usage(10_000) };
    for (let i = 0; i < 9; i++) await open("load-" + i);
    await sleep(3_000);
    result.pages10 = {
      typing: await typed(300),
      usage: await usage(10_000),
      rates: await Promise.all(["channel", "load-0", "load-8"].map(name => rate(name, 3_000))),
    };
    return result;
  });
} catch (error) {
  report.fatal = String((error as Error).stack ?? error).slice(0, 1500);
  log("FATAL", report.fatal);
  await shot("fatal").catch(() => undefined);
} finally {
  report.finished = new Date().toISOString();
  save();
  await run(["cp", "-R", join(home, "logs"), join(out, "logs")]);
  app?.kill();
  await run([runtime, "daemon", "stop"], environment, 30_000);
  process.exit(0);
}
