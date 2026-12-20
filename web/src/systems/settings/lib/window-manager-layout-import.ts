import { LayoutEditorError } from "./window-manager-layout-errors";

export type LayoutConversionSource = "file" | "saved";

/**
 * Reads an imported file into the wire object the daemon converts. A file that
 * cannot be read, is empty, is not JSON, or is JSON but not an object fails with
 * product wording; parser text never reaches the editor.
 */
export async function readLayoutFile(file: File): Promise<Record<string, unknown>> {
  let text: string;
  try {
    text = await file.text();
  } catch {
    throw new LayoutEditorError("readFile");
  }
  let value: unknown;
  try {
    value = JSON.parse(text);
  } catch {
    throw new LayoutEditorError("invalidFile");
  }
  if (value === null || typeof value !== "object" || Array.isArray(value)) {
    throw new LayoutEditorError("invalidFile");
  }
  return value as Record<string, unknown>;
}

type ConversionFailure = "refused" | "tooLarge" | "failed" | "scope";

interface DaemonAnswer {
  status: number;
  code: string | null;
}

/**
 * The status and code of a daemon answer, read off the error's fields: the
 * Settings adapter's `WindowManagerLayoutsApiError` carries both. They are read
 * structurally, not by class identity, so the rule holds wherever the error was
 * built; transport and schema failures have neither.
 */
function daemonAnswer(cause: unknown): DaemonAnswer | null {
  if (!(cause instanceof Error)) return null;
  const status: unknown = Reflect.get(cause, "status");
  const code: unknown = Reflect.get(cause, "code");
  if (typeof status !== "number") return null;
  return { status, code: typeof code === "string" ? code : null };
}

/** 4xx answers by what they are about; any status not listed is a check that did not finish. */
const FAILURE_BY_STATUS: Readonly<Record<number, ConversionFailure>> = {
  400: "scope",
  401: "scope",
  403: "scope",
  404: "scope",
  409: "scope",
  413: "tooLarge",
  422: "refused",
};

/** Codes that override their status: a 400 about the document, and a 409 cured by a fresh revision. */
const FAILURE_BY_CODE: Readonly<Record<string, ConversionFailure>> = {
  window_binding_invalid: "refused",
  window_manager_revision_conflict: "failed",
};

function conversionFailure(cause: unknown): ConversionFailure {
  const answer = daemonAnswer(cause);
  if (answer === null) return "failed";
  const byCode = answer.code === null ? undefined : FAILURE_BY_CODE[answer.code];
  return byCode ?? FAILURE_BY_STATUS[answer.status] ?? "failed";
}

/**
 * Words a conversion failure. The daemon's refusal body carries an error code,
 * and transport or schema failures carry engine text, so neither is shown. Only
 * a refusal of the document itself names the document; a missing project or
 * profile, or an authorization refusal, says so without blaming the file.
 */
export function layoutConversionError(
  cause: unknown,
  source: LayoutConversionSource
): LayoutEditorError {
  if (cause instanceof LayoutEditorError) return cause;
  const failure = conversionFailure(cause);
  if (failure === "scope") return new LayoutEditorError("scope");
  if (source === "saved") {
    return new LayoutEditorError(failure === "failed" ? "savedFailed" : "savedRefused");
  }
  return new LayoutEditorError(failure);
}
