// Replay the synthetic Pix callbacks against a journal keyed by payment intent.
import { readFileSync } from "node:fs";

function readRows(name) {
  const text = readFileSync(new URL(name, import.meta.url), "utf8").trim();
  const [header, ...lines] = text.split(/\r?\n/);
  const columns = header.split(",");
  return lines.map(line => {
    const fields = line.split(",");
    if (fields.length !== columns.length) throw new Error(`Invalid row in ${name}`);
    return Object.fromEntries(columns.map((column, index) => [column, fields[index]]));
  });
}

const receipts = new Set();
const journal = new Map();
let callbacks = 0;
let excessEntries = 0;
for (const row of readRows("replay-cohorts.csv")) {
  const intents = Number(row.intents);
  const copies = Number(row.callbacks_per_intent);
  if (
    !Number.isSafeInteger(intents) ||
    intents < 1 ||
    !Number.isSafeInteger(copies) ||
    copies < 1
  ) {
    throw new Error(`Invalid replay cohort ${row.cohort}`);
  }
  for (let i = 1; i <= intents; i++) {
    const intent = `${row.cohort}/${i}`;
    receipts.add(intent);
    for (let delivery = 0; delivery < copies; delivery++) {
      // A redelivery reuses the event ID. A late acknowledgement has a new event ID for the same intent.
      const event = row.cohort === "late_ack_after_retry" ? `${intent}/${delivery}` : `${intent}/0`;
      callbacks++;
      if (journal.has(intent)) {
        excessEntries++;
        continue;
      }
      journal.set(intent, event);
    }
  }
  console.log(`${row.cohort}: ${intents} intents, ${intents * copies} callbacks`);
}

let duplicateDebits = 0;
let driftCents = 0;
let reversalCents = 0;
for (const row of readRows("ledger-exceptions.csv")) {
  const amountCents = Math.round(Number(row.amount_brl) * 100);
  const entries = Number(row.ledger_entries);
  const debits = Number(row.provider_debits);
  if (!Number.isSafeInteger(debits) || debits < 1)
    throw new Error(`Invalid bank debit count for ${row.intent}`);
  duplicateDebits += debits - 1;
  driftCents += (entries - debits) * amountCents;
  if (row.repair === "reverse_shadow_entry" && entries === debits + 1) reversalCents += amountCents;
}
const residual = driftCents - reversalCents;
console.log(
  `Replay: ${receipts.size} intents, ${callbacks} callbacks, ${journal.size} journal rows.`
);
console.log(
  `Suppressed ${excessEntries} repeated postings. Reversed BRL ${(reversalCents / 100).toFixed(2)} in shadow entries.`
);
console.log(`Residual drift: BRL ${(residual / 100).toFixed(2)}.`);
console.log(`Duplicate provider debits in the bank receipts: ${duplicateDebits}.`);
if (journal.size !== receipts.size || residual !== 0 || duplicateDebits !== 0) process.exitCode = 1;
