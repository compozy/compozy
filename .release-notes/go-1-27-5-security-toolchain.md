---
title: Built CompozyOS with the Go 1.27.5 security release
type: fix
---

Release binaries and the container image now build with Go 1.27.5. This picks up the upstream
security fixes in `encoding/json`, `mime/multipart`, `net/http`, `crypto/x509`, cgo, the `go`
command, the compiler and the linker from Go 1.27.4 and Go 1.27.5. Source builds require Go 1.27.5.
No operator action is required.
