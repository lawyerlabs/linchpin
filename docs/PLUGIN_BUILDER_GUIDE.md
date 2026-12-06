# Building a Linchpin Plugin

This is the working guide for agents and developers who build a **third-party Linchpin plugin**. It turns the
[plugin reference](./PLUGINS.md) into a build order and a release checklist. First-party modules such as Finance
follow a different build, migration and licensing contract: see
[ADR-005: Module contract](./adr-005-module-contract.md).

The reference and the code are authoritative. Check every claim here against the host version you ship.

## Before you start

Record these items in the plugin issue or PR:

- The target host version.
- The workspace operation the plugin adds.
- Who may invoke the plugin.

**Where plugins run.** The host loads installed plugins at startup and mounts their tenant routes in the core router.
Any workspace member can list the workspace's plugins; enabling, disabling and changing settings need the
settings permission. See `ListTenantPlugins` in [`cmd/api/handlers_plugin.go`](../cmd/api/handlers_plugin.go).

## Build a first working plugin

### 1. Write the manifest

Put `plugin.yaml` at the repository root. The manifest needs:

- a stable `name`, a `display_name`, a semantic `version` and `sdk_contract_version: v1`.
- a `min_host_version` set to the host version you tested against.
- only the permissions the plugin uses. A route needs `routes:register` and an event subscription needs
  `hooks:register`. Validation rejects a manifest that is missing either permission.

Each declared method, handler path and event name must match the implementation.

Sources: [manifest parser and validation](../internal/plugin/manifest.go),
[permission registry](../internal/plugin/permissions.go), [hook catalog](../internal/plugin/hooks.go).

### 2. Choose the smallest runtime the feature needs

| Need | Use |
|---|---|
| A card, link or action in an existing screen | A declarative frontend slot. No backend is needed. |
| A backend that the operator runs | `backend.runtime: http` with a loopback `base_url`. |
| A backend that the host starts and supervises | `backend.runtime: package` with a plugin-local executable. |

For a new Go backend, use the package runtime, which supplies the address and secret. Build the executable inside the
declared package. The executable must:

- listen on `LINCHPIN_RUNTIME_ADDR`.
- serve the authenticated health endpoint at `/__linchpin/health`.
- use exact handler paths.

The Go SDK, `github.com/lawtrepreneur/sdk-accounting`, provides `NewRouter`, `HandleRoute` and `HandleHook`. These
handle bearer authentication and the health endpoint. The SDK repository may not be public. Without access to it,
implement the wire contract in [PLUGINS.md § Runtime Contract](./PLUGINS.md#runtime-contract) directly. Source:
[package runtime](../internal/plugin/runtime_package.go).

### 3. Handle credentials and tenant identity correctly

- Authenticate every incoming runtime call, including health checks, against `Authorization: Bearer
  $LINCHPIN_RUNTIME_SECRET`. Use a constant-time comparison.
- Take the tenant from the host. For a route, read the `X-Linchpin-Tenant-ID` header. For a hook, read
  `event.tenant_id` in the envelope. Never accept a tenant ID from the caller's body or query.
- Scope every stored record and every lookup to that tenant. The host does not isolate plugin storage for you.
- The runtime secret only authenticates calls from the host to the plugin. A call from the plugin back to the host API
  needs a separately provisioned API bearer token, scoped as narrowly as possible.
- Keep both credentials out of logs, manifests and responses.
- The package supervisor manages the process lifecycle. It does not isolate the process at the OS level. Sandboxing is
  the operator's responsibility.

Sources: [HTTP forwarding contract](../internal/plugin/runtime_http.go),
[runtime contract tests](../internal/plugin/runtime_contract_test.go).

### 4. Confirm the extension point exists

- **UI.** Find the slot that is mounted in the target screen. Use a declarative card, link or action, or have the
  operator bundle and register a Svelte component with `registerPluginFrontendComponent`. Installing a repository does
  not load its browser code. Sources: [frontend plugin manager](../frontend/src/lib/plugins/manager.ts),
  [component registry](../frontend/src/lib/plugins/componentRegistry.ts).
- **Persistence.** The host validates `database.migrations` and requires the `database:migrate` permission for it, but
  **it does not run plugin SQL**. Do not promise that tables are created automatically. Pick a storage path the plugin
  controls, such as its own database or files owned by the runtime, and document how it is created, upgraded and
  removed. Source: [install and enable](../internal/plugin/service.go).

## Install and prove it

Use a disposable, Finance-enabled installation with synthetic workspaces. Record:

- the host build, the SDK revision and the plugin release.
- the grants requested.
- the exact install and enable commands.

An instance administrator installs the plugin and grants its permissions. An instance administrator is an owner or
admin of the tenant in the admin token. Enable the plugin for the intended workspace before testing a tenant route.

To test a route plugin, use the host CLI with the test workspace selected:

```sh
oa admin plugins runtime status --id "$PLUGIN_ID"
oa plugins runtime invoke --id "$PLUGIN_ID" --method GET --path /summary
```

Replace `/summary` with a route declared in the manifest. To test a hook plugin, trigger the host event with synthetic
data. To test a UI plugin, open the target screen as an authorized user. Calling the executable directly only proves
that the handler works. It does not prove the host integration.

## Release checklist

Keep this evidence in the plugin PR or release notes.

| Check | Evidence |
|---|---|
| Install and enable | Exact versions, grants and workspace enablement. For a package runtime, a healthy runtime status. |
| Normal operation | For each advertised capability, one real host-proxied route response, one hook delivery or one rendered slot. |
| Access boundaries | A call without the runtime credential is rejected. A second workspace cannot see the first workspace's records. Disabling the plugin removes its tenant behavior. Practice-only mode suspends discovery and execution. |
| Recovery | The plugin works after it is disabled and enabled again. A supervised backend still passes its health check and keeps tenant behavior after a restart (`oa admin plugins runtime restart --id "$PLUGIN_ID"`). The notes say what happens to stored data on upgrade and on uninstall. |
| Compatibility | `sdk_contract_version`, `min_host_version` and the host builds that were tested. |

In the plugin repository, test the handlers and tenant scoping, then run the checks above against an installed host. If
you change the host plugin contract, run `go test ./internal/plugin` in the host checkout. Sources:
[host lifecycle tests](../internal/plugin/plugin_lifecycle_contract_test.go),
[package runtime tests](../internal/plugin/runtime_package_test.go).

## Distribution

Check the installation policy of the target host, then supply the release metadata and integrity evidence it requires.
The plugin service can verify releases. With strict install, an install must match exactly one trusted release in a
registry, pinned to a commit and an artifact SHA-256. The stock API server does not turn strict install on yet, and
issue #35 tracks that work. Sources: [PLUGINS.md § Plugin Distribution](./PLUGINS.md#plugin-distribution),
[release verification](../internal/plugin/registry_release.go),
[strict-install fixtures](../internal/plugin/strict_install_test.go).
