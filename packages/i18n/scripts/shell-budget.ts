import { appendFileSync, readFileSync } from "node:fs";
import { compareShellBudget } from "./bundle.ts";

function measure(path: string): number {
  return JSON.parse(readFileSync(path, "utf8")).shellGzipBytes;
}

const base = measure(".tmp/shell-reference.json");
const head = measure("web/.artifacts/i18n-bundle.json");
const summary = `Shell gzip size was ${base} bytes on the PR base and ${head} bytes on this build.\n`;
console.log(summary);
if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, summary);
compareShellBudget(base, head);
