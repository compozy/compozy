# Release recovery

For an isolated external failure, use `gh run rerun <run-id> --failed` to retain
successful jobs. A rerun uses the original workflow revision, so it cannot apply
a workflow repair merged later.

After a workflow repair, dispatch `release.yml` from `main` with the original
`release_ref`, `release_version`, and `release_channel`, plus
`desktop_artifacts_run_id=<original-run-id>`. The source run must be complete,
belong to this repository's release workflow, and target the exact release
commit. The workflow can build a missing installer only before GitHub has a draft or release for that version.
After that, reuse every original installer within 14 days. A new build cannot replace an installer in the signed checksum list.
If an artifact expires, stop recovery and prepare a new release. Never move a public tag.

The workflow compares the channel generation with the release version after a recovery.
A missing or older channel must advance before npm publication. The installer and npm smoke jobs must both pass.
Release pushes and recovery dispatches share one publication group. GitHub keeps one waiting run and replaces it on another dispatch.
Wait for the current publication to finish before you start another recovery.

The Intel macOS production job forces Apple's ticket requests to HTTPS over TCP
because GitHub-hosted Intel runners drop HTTP/3 connections with
`NSURLErrorDomain -1005` / `stapler` error 68. This is the upstream mitigation from
[actions/runner-images#14924](https://github.com/actions/runner-images/issues/14924).
Remove the runner-only UDP/443 rule when that upstream networking defect is
resolved. Signature, notarization, stapling, and Gatekeeper checks remain required.

Keep package publication in the normal release workflow so npm OIDC identity and
provenance remain valid. The SDK first-publication prerequisites are documented
in [SDK release publishing](sdk-release-publishing.md).
