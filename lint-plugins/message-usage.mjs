import { appendFileSync, existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { pathToFileURL } from "node:url";
import { parseSync, Visitor } from "oxc-parser";

import { nonProduct } from "./locale-source.mjs";
import { git, previousSources } from "./localized-copy.mjs";

const roots = ["web", "packages", "desktop", "mobile", "extensions", "internal", "sdk/react"];
const catalog = /^(?:packages\/i18n|extensions\/[^/]+)\/messages\/[^/]+\/en\.json$/u;
// Android draws an alert while the app is closed. It reads the same words without their domain.
const androidWords = /^mobile\/modules\/compozy-bridge\/.*\.kt$/u;
const messageKey = /^[a-z][a-z0-9]*_[a-z0-9_]+$/u;

function relevant(path) {
  if (catalog.test(path) || androidWords.test(path)) return true;
  if (nonProduct.test(path) || /\/(?:testdata|e2e|sqlcgen|vendor)\/|_test\.go$/u.test(path))
    return false;
  return /\.(?:[jt]sx?|[cm]js|go|html|tmpl)$/u.test(path);
}

function inventory() {
  return { keys: new Map(), references: new Set(), dynamic: new Set() };
}

function record(targets, group, value) {
  for (const data of targets) data[group].add(value);
}

// Include keys passed as values, named imports, and property reads. Comments never count as calls.
function collectClient(path, text, targets) {
  if (!text.includes("@compozy/i18n/messages/")) return;
  const { program, errors } = parseSync(path, text);
  if (errors.length) throw new Error(`Cannot parse ${path}: ${errors[0].message}`);
  const direct = value => {
    if (typeof value === "string" && messageKey.test(value)) record(targets, "references", value);
  };
  new Visitor({
    Identifier(node) {
      direct(node.name);
    },
    Literal(node) {
      direct(node.value);
    },
    TemplateLiteral(node) {
      const prefix = node.quasis[0].value.raw;
      if (node.expressions.length && /^[a-z][a-z0-9_]*_$/u.test(prefix)) {
        record(targets, "dynamic", prefix);
      } else if (!node.expressions.length) direct(prefix);
    },
  }).visit(program);
}

function collectNative(path, text, targets) {
  // Go and server templates read literal names. Some Go calls append a runtime code.
  const source = path.endsWith(".go") ? text.replace(/\/\/[^\n]*|\/\*[\s\S]*?\*\//gu, "") : text;
  for (const match of source.matchAll(/["`]([a-z][a-z0-9_]*_[a-z0-9_]*)["`](\s*\+)?/gu)) {
    record(targets, match[2] && match[1].endsWith("_") ? "dynamic" : "references", match[1]);
  }
}

function collectAndroid(text, targets) {
  for (const match of text.matchAll(/\b(?:get|opt)String\("((?:alert|channel)_[a-z_]*)(\$)?/gu)) {
    record(targets, match[2] ? "dynamic" : "references", `mobile_notifications_${match[1]}`);
  }
}

function collect(path, text, ...targets) {
  if (!text || !relevant(path) || text.startsWith("// Code generated")) return;
  if (catalog.test(path)) {
    for (const key of Object.keys(JSON.parse(text))) {
      for (const data of targets) data.keys.set(key, path);
    }
  } else if (androidWords.test(path)) {
    collectAndroid(text, targets);
  } else if (/\.(?:go|html|tmpl)$/u.test(path)) {
    collectNative(path, text, targets);
  } else {
    collectClient(path, text, targets);
  }
}

function missing({ keys, references, dynamic }) {
  const unused = [];
  const computed = [];
  const prefixes = [...dynamic];
  for (const [key, path] of keys) {
    if (references.has(key)) continue;
    const entries = prefixes.some(prefix => key.startsWith(prefix)) ? computed : unused;
    entries.push({ path, key });
  }
  return { unused, computed };
}

// Compare the complete catalogs, including removed callers in deleted files. Unchanged files
// contribute to both inventories with one read and one parse.
export function messageUsage(files) {
  const before = inventory();
  const after = inventory();
  for (const { path, previous, current } of files) {
    if (previous === current) collect(path, current, before, after);
    else {
      collect(path, previous, before);
      collect(path, current, after);
    }
  }
  const baseline = new Set(missing(before).unused.map(entry => entry.key));
  const { unused, computed } = missing(after);
  return {
    messages: after.keys.size,
    unused,
    computed,
    added: unused.filter(entry => !baseline.has(entry.key)),
  };
}

function paths(args) {
  return git([...args, "--", ...roots])
    .toString()
    .split("\0")
    .filter(relevant);
}

function* files() {
  const changed = new Set(paths(["diff", "-z", "--name-only", "--no-renames", "HEAD^1", "HEAD"]));
  for (const path of paths(["ls-files", "-z"])) {
    if (changed.has(path)) continue;
    const current = readFileSync(path, "utf8");
    yield { path, previous: current, current };
  }
  const modified = [...changed];
  for (let start = 0; start < modified.length; start += 32) {
    const batch = modified.slice(start, start + 32);
    const previous = previousSources(batch);
    for (const [index, path] of batch.entries()) {
      yield {
        path,
        previous: previous[index],
        current: existsSync(path) ? readFileSync(path, "utf8") : "",
      };
    }
  }
}

function report() {
  const result = messageUsage(files());
  mkdirSync(".tmp", { recursive: true });
  writeFileSync(".tmp/i18n-usage.json", JSON.stringify(result, null, 2));
  const summary = `Message keys across the app and extensions: ${result.messages} total, ${result.computed.length} possible dynamic references, ${result.unused.length} unused, ${result.added.length} newly unused.\n`;
  if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, summary);
  console.log(summary);
  for (const { path, key } of result.added.slice(0, 50))
    console.error(`${path}: Remove ${key} in every locale or use it in the product.`);
  if (result.added.length) process.exitCode = 1;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) report();
