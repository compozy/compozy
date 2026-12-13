# Blockers

## Q1 [sent_back]: Expired link handling breaks the download endpoint

Location: internal/billing/export_download.go:44-52
Summary: The handler panics on an expired token.

# Nits

## Q2 [verified]: Retry delay constant is not documented

Location: internal/billing/export_queue.go:20-22
