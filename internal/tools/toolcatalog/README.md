# Shared MCP tool catalogs

A catalog holds the full schemas and presentation fields for one normalized MCP listing.
The executor hashes the raw tools, protocol, transport, runtime name, owner, catalog entry and read-only overrides.
The key excludes authorization headers, workspace IDs, profile IDs and launch IDs.

Each authorized binding supplies its own source.
The registry applies consent, policy and availability for that binding.
The catalog cannot grant access to a tool.

## Read a listing

1. Resolve the authorized source before you read its catalog.
2. Use `SafeTools` with the current secret snapshot.
3. Check the source fields for secrets before you publish a descriptor.
4. Retain masks that the executor applied to credentials for a single request.
5. Copy the schemas before you give them to a caller that can change them.

The catalog retains at most two safe views.
A new secret that matches no metadata can use the same view.
A stale snapshot cannot expose a newly registered secret.
Tests call `Verify` after consumers read a catalog to detect changes to shared fields and schema bytes.

## Hosted tools

The SDK tool key covers the complete wire value and the structured result requirement.
The proxy registers a separate handler for each binding.
A change to the alias, metadata or listed schema can change the SDK tool key.

Before each HTTP or stdio `tools/list`, the proxy sends the installed digest to the daemon.
The daemon checks the binding and computes its current projection.
The proxy holds one lock while it checks the digest, applies changes and reads the SDK list.
It retries an unchanged response if a stream update changed the installed digest.
It returns an error after three such attempts or if the refresh fails.
The stdio stream can still send `tools/list_changed` between requests.

## Retention

The interner holds weak pointers.
A cleanup removes a key only if the key still identifies the same value.
The memory counters report live catalogs and the encoded size of their full normalized listings.
They exclude SDK objects, safe views and binding data.
