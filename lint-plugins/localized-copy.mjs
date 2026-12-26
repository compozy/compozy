import { execFileSync } from "node:child_process";
import { appendFileSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { pathToFileURL } from "node:url";
import { parseSync, Visitor } from "oxc-parser";

import { nonProduct, scopes } from "./locale-source.mjs";

const attributes = new Set([
  "alt",
  "aria-label",
  "aria-placeholder",
  "aria-description",
  "aria-valuetext",
  "label",
  "placeholder",
  "searchPlaceholder",
  "inputPlaceholder",
  "title",
  "description",
  "tooltip",
  "emptyText",
  "loadingText",
  "errorMessage",
  "helperText",
  "accessibilityLabel",
  "accessibilityHint",
  "headerTitle",
  "headerBackTitle",
]);
// Screen options of React Navigation. `title` and `placeholder` need the options object as context.
const screenOptions = new Set(["options", "screenOptions"]);
const screenText = new Set(["title", "placeholder"]);
const nativeText = new Set([
  "accessibilityLabel",
  "accessibilityHint",
  "headerTitle",
  "headerBackTitle",
  "cancelButtonText",
]);
const excludedElements = new Set(["code", "pre", "kbd", "script", "style"]);
const technical =
  /^(?:https?:\/\/\S+|[\w.-]+@\S+|(?:\.{0,2}\/|~\/|[a-zA-Z]:\\)\S*|#\S+|[\w-]+\.[\w.-]+|\w+(?:[_:/][\w.-]+)+|sess-[a-f\d]+|ACP|API|CLI|HTTP|HTTPS|JSON|JSON-RPC|MCP|OAuth|SSH|UDS|URL|CompozyOS|Compozy Pro|GitHub|GitLab|OpenAI|macOS|Windows|Linux)$/;
const descriptorKeys = new Set([
  "id",
  "key",
  "value",
  "path",
  "href",
  "to",
  "route",
  "icon",
  "onSelect",
  "children",
]);

function propertyName(property) {
  if (property.type !== "Property" || property.computed) return undefined;
  return property.key.name ?? property.key.value;
}

function visibleLiterals(node, visit) {
  if (!node) return;
  if (node.type === "Literal" || node.type === "JSXText") {
    if (typeof node.value === "string") visit(node, node.value);
  } else if (node.type === "JSXExpressionContainer") {
    visibleLiterals(node.expression, visit);
  } else if (node.type === "TemplateLiteral") {
    for (const part of node.quasis) visit(part, part.value.raw);
    for (const expression of node.expressions) visibleLiterals(expression, visit);
  } else if (node.type === "BinaryExpression" && node.operator === "+") {
    visibleLiterals(node.left, visit);
    visibleLiterals(node.right, visit);
  } else if (node.type === "ConditionalExpression") {
    visibleLiterals(node.consequent, visit);
    visibleLiterals(node.alternate, visit);
  } else if (node.type === "LogicalExpression") {
    visibleLiterals(node.right, visit);
  }
}

export function copyFindings(path, source) {
  if (nonProduct.test(path) || !/\.[jt]sx?$/.test(path)) return [];
  const { program, errors, comments } = parseSync(path, source);
  if (errors.length) throw new Error(`Cannot parse ${path}: ${errors[0].message}`);
  const findings = [];
  const toastOptions = new Set();
  const screenObjects = new Set();
  const alertButtons = new Set();
  const exemptions = comments.filter(comment => /\bi18n-keep:\s+\S+/.test(comment.value));
  function inspect(node, kind) {
    visibleLiterals(node, (token, raw) => {
      const text = raw.trim().replace(/\s+/gu, " ");
      if (!/\p{L}{2}/u.test(text) || technical.test(text)) return;
      // Only the adjacent expression can retain a documented product or protocol name.
      if (
        exemptions.some(
          comment =>
            comment.end <= token.start && /^[\s{}]*$/.test(source.slice(comment.end, token.start))
        )
      )
        return;
      const line = source.slice(0, token.start).split("\n").length;
      findings.push({ path, line, kind, text });
    });
  }
  new Visitor({
    JSXElement(node) {
      if (excludedElements.has(node.openingElement.name.name)) return;
      for (const child of node.children) inspect(child, "text");
    },
    JSXFragment(node) {
      for (const child of node.children) inspect(child, "text");
    },
    JSXAttribute(node) {
      if (attributes.has(node.name.name)) inspect(node.value, node.name.name);
      if (screenOptions.has(node.name.name)) screenObjects.add(node.value?.expression);
    },
    ObjectExpression(node) {
      for (const property of node.properties) {
        const key = propertyName(property);
        if (key === "headerSearchBarOptions") screenObjects.add(property.value);
        if (
          nativeText.has(key) ||
          (screenObjects.has(node) && screenText.has(key)) ||
          (alertButtons.has(node) && key === "text")
        )
          inspect(property.value, key);
      }
      const notification = toastOptions.has(node);
      if (
        !notification &&
        !node.properties.some(property => descriptorKeys.has(propertyName(property)))
      )
        return;
      for (const property of node.properties) {
        const key = propertyName(property);
        // The loop above read the title of a screen.
        if (screenObjects.has(node) && screenText.has(key)) continue;
        if (key === "title" || key === "label" || (notification && key === "description")) {
          inspect(property.value, key);
        }
      }
    },
    CallExpression(node) {
      const callee = node.callee;
      const toast =
        (callee.type === "Identifier" && callee.name === "toast") ||
        (callee.type === "MemberExpression" && callee.object.name === "toast");
      if (toast) {
        inspect(node.arguments[0], "toast");
        for (const arg of node.arguments) {
          if (arg.type === "ObjectExpression") toastOptions.add(arg);
        }
      }
      const [first, second, third] = node.arguments;
      if (callee.type === "MemberExpression" && callee.object.name === "Alert") {
        inspect(first, "alert");
        inspect(second, "alert");
        for (const button of third?.type === "ArrayExpression" ? third.elements : [])
          if (button?.type === "ObjectExpression") alertButtons.add(button);
      }
      if (callee.type !== "Identifier") return;
      if (callee.name === "notifyUser" && first?.type === "ObjectExpression") {
        for (const property of first.properties) {
          if (propertyName(property) === "message") inspect(property.value, "message");
        }
      } else if (callee.name === "normalizeError") {
        inspect(second, "fallback");
      } else if (callee.name === "defaultApiErrorMessage") {
        inspect(first, "fallback");
      } else if (["alert", "confirm", "prompt"].includes(callee.name)) {
        inspect(first, callee.name);
      }
    },
  }).visit(program);
  return findings;
}

// Compare occurrences, so a second copy of an existing literal still fails.
export function additions(previous, current) {
  const counts = new Map();
  const key = row => JSON.stringify([row.kind, row.text]);
  for (const row of previous) counts.set(key(row), (counts.get(key(row)) ?? 0) + 1);
  return current.filter(row => {
    const remaining = counts.get(key(row)) ?? 0;
    if (!remaining) return true;
    counts.set(key(row), remaining - 1);
    return false;
  });
}

export function git(args, input) {
  return execFileSync("git", args, { input, maxBuffer: 32 * 1024 * 1024 });
}

// Read each batch with one Git process. Git counts blob bytes, including multibyte UTF-8 text.
export function previousSources(paths) {
  const data = git(["cat-file", "--batch"], paths.map(path => "HEAD^1:" + path + "\n").join(""));
  let offset = 0;
  return paths.map(() => {
    const end = data.indexOf(10, offset);
    const header = data.toString("utf8", offset, end);
    offset = end + 1;
    if (header.endsWith(" missing")) return "";
    const size = Number(/ blob (\d+)$/.exec(header)?.[1]);
    if (!Number.isSafeInteger(size)) throw new Error("Cannot read the base revision.");
    const value = data.toString("utf8", offset, offset + size);
    offset += size + 1;
    return value;
  });
}

function report() {
  git(["rev-parse", "--verify", "HEAD^1"]);
  const guard = "lint-plugins/localized-copy.mjs";
  const changed = new Set(
    git([
      "diff",
      "--name-only",
      "-z",
      "--no-renames",
      "--diff-filter=ACMT",
      "HEAD^1",
      "HEAD",
      "--",
      guard,
      ...scopes,
    ])
      .toString()
      .split("\0")
  );
  const full = changed.has(guard) || process.env.I18N_FULL_INVENTORY === "true";
  const paths = full
    ? git(["ls-files", "-z", "--", ...scopes])
        .toString()
        .split("\0")
    : [...changed];
  const files = paths.filter(path => !nonProduct.test(path) && /\.[jt]sx?$/.test(path));
  const candidates = [];
  const added = [];
  for (let start = 0; start < files.length; start += 32) {
    const batch = files.slice(start, start + 32);
    const modified = batch.filter(path => changed.has(path));
    const before = modified.length ? previousSources(modified) : [];
    for (const path of batch) {
      const current = copyFindings(path, readFileSync(path, "utf8"));
      candidates.push(...current);
      const index = modified.indexOf(path);
      if (index !== -1) added.push(...additions(copyFindings(path, before[index]), current));
    }
  }
  mkdirSync(".tmp", { recursive: true });
  writeFileSync(
    ".tmp/i18n-copy.json",
    JSON.stringify({ full, files: files.length, added, candidates }, null, 2)
  );
  const summary = `UI copy across ${files.length} files: ${candidates.length} literal candidates, ${added.length} new.\n`;
  if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, summary);
  console.log(summary);
  for (const entry of added.slice(0, 50)) {
    console.error(
      `${entry.path}:${entry.line} Move the ${entry.kind} text into a message catalog. ${entry.text.slice(0, 100)}`
    );
  }
  if (added.length) process.exitCode = 1;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) report();
