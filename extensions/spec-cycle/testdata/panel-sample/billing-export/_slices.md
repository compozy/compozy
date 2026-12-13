# Billing export build plan

| Slice | Layer    | Depends on | Scope                                          | Spec refs |
| ----- | -------- | ---------- | ---------------------------------------------- | --------- |
| S1    | backend  | none       | Export job schema and SQLite migration         | SC-1      |
| S2    | backend  | S1         | Streaming CSV and Parquet writer               | SC-2      |
| S3    | backend  | S1         | Audit ledger event emitter and retention       | SC-3      |
| S4    | backend  | S2, S3     | HTTP export endpoints and signed download URLs | SC-4      |
| S5    | backend  | S2         | Async export queue runner and retry policy     | SC-5      |
| S6    | frontend | S4         | Export dialog with format and range controls   | SC-6      |
| S7    | frontend | S5, S6     | Export history drawer and live download state  | SC-7      |
| S8    | frontend | S4         | Billing settings export permissions panel      | SC-8      |
| S9    | docs     | S7, S8     | CLI reference, OpenAPI spec and operator guide | SC-9      |
