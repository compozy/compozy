import { readFile } from "node:fs/promises";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

import { createClient } from "@hey-api/openapi-ts";
import { parseSync, visitorKeys } from "oxc-parser";

function collectDeclarationText(source) {
  const { program, comments } = parseSync("sdk.gen.ts", source);
  const commentsByEnd = new Map(
    comments.map(comment => [
      comment.start + source.slice(comment.start, comment.end).trimEnd().length,
      comment.start,
    ])
  );
  const names = new Map();

  function record(name, declaration) {
    if (name?.type !== "Identifier") return;

    // ESTree spans skip leading trivia, including the generated stability JSDoc.
    let start = declaration.start;
    while (start > 0) {
      start = source.slice(0, start).trimEnd().length;
      const commentStart = commentsByEnd.get(start);
      if (commentStart === undefined) break;
      start = commentStart;
    }
    names.set(name.name, source.slice(start, declaration.end));
  }

  function visit(node, parent, grandparent) {
    if (node.type === "VariableDeclarator") {
      const declaration =
        grandparent?.declaration === parent ||
        grandparent?.init === parent ||
        grandparent?.left === parent
          ? grandparent
          : parent;
      record(node.id, declaration);
    } else if (node.type === "CatchClause") {
      record(node.param, parent);
    } else if (
      ((node.type === "MethodDefinition" || node.type === "TSAbstractMethodDefinition") &&
        node.kind === "method") ||
      (node.type === "Property" && node.method)
    ) {
      if (!node.computed) record(node.key, node);
    }

    for (const key of visitorKeys[node.type]) {
      const children = node[key];
      if (Array.isArray(children)) {
        for (const child of children) {
          if (child) visit(child, node, parent);
        }
      } else if (children) {
        visit(children, node, parent);
      }
    }
  }

  visit(program);
  return names;
}

const runtimeArgs = process.argv.slice(1);
const args = runtimeArgs[0]?.endsWith("generate-sdk.mjs") ? runtimeArgs.slice(1) : runtimeArgs;
const [input, configPath, output] = args;
if (!input || !configPath || !output) {
  throw new Error("usage: generate-sdk.mjs <openapi-path> <config-path> <output-directory>");
}
const { createSDKConfigs, sdkOperations } = await import(pathToFileURL(resolve(configPath)).href);
const configs = createSDKConfigs(resolve(input), resolve(output));
for (const config of configs) await createClient(config);

const operations = sdkOperations(resolve(input));
for (const [job, isStream] of [
  ["sdk", false],
  ["sse", true],
]) {
  const streamPath = resolve(output, job, "core/serverSentEvents.gen.ts");
  const streamSource = await readFile(streamPath, "utf8");
  const cancellation = "            void reader.cancel().catch(() => {});";
  if (streamSource.split(cancellation).length !== 2) {
    throw new Error(`SDK job ${job} is missing the patched stream cancellation template`);
  }
  const source = await readFile(resolve(output, job, "sdk.gen.ts"), "utf8");
  const types = await readFile(resolve(output, job, "types.gen.ts"), "utf8");
  const names = collectDeclarationText(source);
  for (const operation of operations) {
    const expected = !operation.prompt && !operation.websocket && operation.stream === isStream;
    if (names.has(operation.id) !== expected) {
      throw new Error(
        `SDK job ${job} ${expected ? "omitted" : "unexpectedly includes"} ${operation.id}`
      );
    }
    if (
      expected &&
      operation.stability &&
      !names.get(operation.id).includes(`@stability ${operation.stability}`)
    ) {
      throw new Error(`SDK operation ${operation.id} lost its stability documentation`);
    }
    if (
      expected &&
      !types.includes(`export type ${operation.id[0].toUpperCase()}${operation.id.slice(1)}Data =`)
    ) {
      throw new Error(`SDK operation ${operation.id} lost its operation-id type name`);
    }
  }
  if (/export type (Get|Post|Put|Patch|Delete)Api/.test(types)) {
    throw new Error(`SDK job ${job} generated path-based type names`);
  }
}
