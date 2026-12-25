---
id: RT-network-proxy
area: RT
title: Work on a network that allows internet access only through a proxy
persona: Dora
journey:
expected: The daemon, extensions, hooks, local MCP servers and isolated agents use the proxy of the shell or of the user service, local requests stay direct, and an address with a password reaches no child program, log or status answer.
entry_points: HTTPS_PROXY, HTTP_PROXY, ALL_PROXY and NO_PROXY; compozy service install; compozy service status; desktop app environment
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-daemon-restart-continuation; RT-mcp-stdio-session-reuse
---

Use a disposable machine whose firewall drops each outbound connection except the connection to a local
HTTP proxy. The proxy logs each `CONNECT` target. Prepare a second proxy that needs a user name and a
password.

1. Export `HTTPS_PROXY` without a password and start the daemon from that shell. Sign in. Start a local
   MCP server through `npx`, an extension and a hook that each print their environment and read one
   public address. Verify that each one reaches the address, and that the proxy log has the requests.
2. Verify that each of the three environments has `NO_PROXY` and `no_proxy` with `localhost`, `127.0.0.1`
   and `::1`. Set `NO_PROXY=.corp.example` in the shell, start the daemon again and verify that this entry
   stays in the list.
3. Set `HTTPS_PROXY` in the definition of the MCP server to the other proxy. Verify that only this server
   uses it.
4. Set `env_policy = "isolated"` for one provider. Verify that its agent answers a prompt.
5. Export an address with a password and start the daemon again. Verify that sign-in still works, that no
   extension, hook or MCP server has the address, and that the daemon log has one warning for each
   variable. Search the log, `compozy status -o json` and a support bundle for the password. Verify that
   no result appears.
6. Run `compozy service install` on Linux and on macOS with a proxy, `SSL_CERT_FILE` and a second proxy
   variable with a password. Verify that the service signs in, that the warning names the variable that
   stays out, and that `compozy service status` shows the other names without values, in English and in
   Portuguese. Verify the `environment` list with `--json`.
7. Install the service again from a shell without the variables. Verify that the status shows no names.
8. Follow the steps for the desktop app in the page "Networks and proxies" on macOS, Linux and Windows.
9. Install an extension from GitHub on this network. Verify that the request does not reach the proxy, as
   the page says.

QA impact 2026-12-25: the daemon passes the proxy variables to programs with a limited environment, and the
user service keeps them. Not walked.
