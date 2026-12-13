# Blockers

## R1 [sent_back]: Expired download links return a server error

Location: internal/billing/export_download.go:40-58
Summary: An expired signed URL raises a 500 instead of offering a fresh link.
Evidence: GET /exports/42/download with an expired token returns 500.

## R2 [sent_back]: Export role check skips workspace owners

Location: internal/billing/export_permissions.go:12-30
Summary: Workspace owners without the billing role can start exports.

# Nits

## R3: Column header casing differs between CSV and Parquet

Location: internal/billing/export_writer.go:88-96

# Deferred Or Follow-Up

## R4: Add a progress estimate to long exports
