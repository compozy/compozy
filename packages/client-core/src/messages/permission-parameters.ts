import { isRecord } from "../internal/records";

/** The daemon puts this mark in the place of a secret value. */
const PROTECTED_MARK = "[REDACTED]";
const ENVIRONMENT_KEY = "env";

/** One field of a tool input, as a decision surface lists it next to the command. */
export interface PermissionParameter {
  readonly name: string;
  /** Null when the daemon protects the full value. */
  readonly value: string | null;
  /** True when the daemon protects the value or a part of it. */
  readonly protected: boolean;
}

function parameter(name: string, input: unknown): PermissionParameter {
  const text = typeof input === "string" && input !== "" ? input : (JSON.stringify(input) ?? "");
  return {
    name,
    value: text === PROTECTED_MARK ? null : text,
    protected: text.includes(PROTECTED_MARK),
  };
}

/**
 * The fields of a tool input that the surface does not show in another form. Each environment
 * variable gets its own row, because one of them can change what the command does.
 */
export function permissionParameters(
  toolInput: Record<string, unknown>,
  shown: readonly string[] = []
): PermissionParameter[] {
  return Object.entries(toolInput).flatMap(([name, input]) => {
    if (input == null || shown.includes(name)) return [];
    if (name === ENVIRONMENT_KEY && isRecord(input)) {
      return Object.entries(input).map(([key, value]) => parameter(`${name}.${key}`, value));
    }
    return [parameter(name, input)];
  });
}
