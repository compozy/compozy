import { readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";

const resolve = createRequire(new URL("../web/package.json", import.meta.url)).resolve;
const source = readFileSync(resolve("msw/mockServiceWorker.js"), "utf8");
const output = new URL("../web/public/mockServiceWorker.js", import.meta.url);

writeFileSync(output, "// Code generated from msw/mockServiceWorker.js. DO NOT EDIT.\n" + source);
