---
title: Expired MCP sign-ins renew in the background
type: fix
---

An MCP server whose OAuth access token expired could show **Sign in** in the composer, even when
CompozyOS could renew the token itself. The composer now uses the same rule as Settings. A server
with callable tools stays ready while renewal is possible.

The daemon checks stored sign-ins once after startup and renews expired tokens in the background.
Reading a server's sign-in status can also start a renewal. If the daemon shuts down during a
renewal, it waits for that renewal to save the new token first.

You still need to sign in again when the server has no usable refresh token or rejects the renewal.
