/**
 * Stable client-side UI identities for controlled `required_reads` and `expected_args` rows.
 * Preserves input focus while editing `id` or argument keys without mutating wire DTOs or
 * falling back to array indices as React keys.
 */

export interface ExpectedArgRow {
  uid: string;
  key: string;
  value: string;
}

interface ReadWithArgs {
  expected_args?: Record<string, string>;
}

let uidCounter = 0;

function nextUid(prefix: string): string {
  uidCounter += 1;
  return `${prefix}-${uidCounter}`;
}

const readUids = new WeakMap<object, string>();
const readArgRows = new WeakMap<object, ExpectedArgRow[]>();

export function stableRequiredReadUid(read: object): string {
  let uid = readUids.get(read);
  if (!uid) {
    uid = nextUid("req-read");
    readUids.set(read, uid);
  }
  return uid;
}

export function stableExpectedArgRows(read: ReadWithArgs): ExpectedArgRow[] {
  let rows = readArgRows.get(read);
  if (!rows) {
    rows = Object.entries(read.expected_args ?? {}).map(([key, value]) => ({
      uid: nextUid("req-arg"),
      key,
      value,
    }));
    readArgRows.set(read, rows);
  }
  return rows;
}

export function expectedArgsFromRows(
  rows: readonly ExpectedArgRow[]
): Record<string, string> | undefined {
  const record: Record<string, string> = {};
  let count = 0;
  for (const row of rows) {
    const trimmed = row.key.trim();
    if (!trimmed) continue;
    record[trimmed] = row.value;
    count += 1;
  }
  return count > 0 ? record : undefined;
}

export function patchRequiredRead<T extends ReadWithArgs>(
  previous: T,
  patch: Partial<T>,
  nextArgs?: ExpectedArgRow[]
): T {
  const next = { ...previous, ...patch };
  readUids.set(next, stableRequiredReadUid(previous));
  const preservedArgs = nextArgs ?? readArgRows.get(previous);
  if (preservedArgs) {
    readArgRows.set(next, preservedArgs);
  }
  return next;
}

export function appendExpectedArgRow<T extends ReadWithArgs>(read: T): T {
  const nextRows = [
    ...stableExpectedArgRows(read),
    { uid: nextUid("req-arg"), key: "", value: "" },
  ];
  return patchRequiredRead(
    read,
    { expected_args: expectedArgsFromRows(nextRows) } as Partial<T>,
    nextRows
  );
}

export function updateExpectedArgRow<T extends ReadWithArgs>(
  read: T,
  uid: string,
  patch: Partial<Pick<ExpectedArgRow, "key" | "value">>
): T {
  const nextRows = stableExpectedArgRows(read).map(row =>
    row.uid === uid ? { ...row, ...patch } : row
  );
  return patchRequiredRead(
    read,
    { expected_args: expectedArgsFromRows(nextRows) } as Partial<T>,
    nextRows
  );
}

export function removeExpectedArgRow<T extends ReadWithArgs>(read: T, uid: string): T {
  const nextRows = stableExpectedArgRows(read).filter(row => row.uid !== uid);
  return patchRequiredRead(
    read,
    { expected_args: expectedArgsFromRows(nextRows) } as Partial<T>,
    nextRows
  );
}
