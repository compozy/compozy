import { createHash, randomUUID } from "node:crypto";
import {
  existsSync,
  mkdirSync,
  readFileSync,
  readdirSync,
  renameSync,
  unlinkSync,
  writeFileSync,
} from "node:fs";
import { join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

import { compileDomain, readDomain } from "./catalog.ts";

const root = fileURLToPath(new URL("../", import.meta.url));

function digest(...inputs: string[]) {
  return createHash("sha256").update(inputs.join("\0")).digest("hex");
}

function read(path: string) {
  return readFileSync(path, "utf8");
}

function publish(path: string, source: string) {
  if (existsSync(path) && read(path) === source) return;
  const temp = path + "." + randomUUID();
  writeFileSync(temp, source);
  renameSync(temp, path);
}

export async function generate(messages = join(root, "messages"), out = join(root, "generated")) {
  const started = performance.now();
  const compiler = digest(
    read(join(root, "package.json")),
    read(join(root, "scripts/catalog.ts")),
    read(join(root, "scripts/generate.ts"))
  );
  const domains = readdirSync(messages, { withFileTypes: true })
    .filter(entry => entry.isDirectory())
    .map(entry => entry.name)
    .sort();
  if (!domains.length) throw new Error("Supply at least one message domain.");
  mkdirSync(out, { recursive: true });
  const outputs = new Set<string>();
  const compiled: string[] = [];
  const owners = new Map<string, string>();
  for (const domain of domains) {
    const en = read(join(messages, domain, "en.json"));
    const pt = read(join(messages, domain, "pt-BR.json"));
    const entries = readDomain(domain, en, pt);
    for (const { key } of entries) {
      if (owners.has(key))
        throw new Error(`Duplicate message ${key} in ${owners.get(key)} and ${domain}.`);
      owners.set(key, domain);
    }
    const [js, types, stamp] = [".js", ".d.ts", ".digest"].map(suffix => {
      outputs.add(domain + suffix);
      return join(out, domain + suffix);
    }) as [string, string, string];
    const input = digest(compiler, domain, en, pt);
    if (
      existsSync(stamp) &&
      existsSync(js) &&
      existsSync(types) &&
      read(stamp) === digest(input, read(js), read(types))
    )
      continue;
    const result = await compileDomain(entries);
    publish(js, result.js);
    publish(types, result.types);
    publish(stamp, digest(input, result.js, result.types));
    compiled.push(domain);
  }
  for (const file of readdirSync(out)) {
    if (/\.(?:js|d\.ts|digest)$/.test(file) && !outputs.has(file)) unlinkSync(join(out, file));
  }
  return {
    domains: domains.length,
    messages: owners.size,
    compiled,
    milliseconds: Math.round(performance.now() - started),
  };
}

if (import.meta.url === pathToFileURL(process.argv[1]!).href) {
  const result = await generate();
  console.log(
    `Paraglide compiled ${result.compiled.length}/${result.domains} domains (${result.messages} messages) in ${result.milliseconds} ms.`
  );
}
