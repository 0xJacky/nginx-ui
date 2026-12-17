---
outline: [2, 3]
---

# Versions and Compatibility

Three version numbers appear in a plugin, and they mean different things:

| Version | Where | What it tracks |
| --- | --- | --- |
| `api_version` | `plugin.json` and the handshake | The generation of the plugin protocol. `1` today. |
| `version` | `plugin.json` | The plugin's own release, in semantic versioning. |
| `min_nginx_ui_version` | `plugin.json` | The oldest Nginx UI release the plugin supports. |

## The Protocol Generation

`api_version` changes only with a breaking change of the protocol: a removed
field, a renamed key, an error code that means something else. Within one
generation the protocol only grows: new optional fields, new capabilities, new
events, new host methods, new slots. Two rules keep that working in both
directions:

- **Ignore what you do not know.** A plugin ignores JSON members, event types
  and slot names it does not recognize, so a newer Nginx UI does not break it.
- **Do not require what is optional.** A plugin treats every optional field as
  possibly absent, so an older Nginx UI that does not send it still works.

The `api_version` of a plugin must equal the one Nginx UI implements. There is
no negotiation: a mismatch fails the handshake with a clear error. When a
second generation exists, both will be documented side by side until the
first is retired, with advance notice.

## The Plugin Version

`version` is yours. Use semantic versioning: raise the major version for
changes that need action from the people using the plugin, the minor version
for new features and the patch version for fixes. A prerelease such as
`1.2.0-beta.1` puts a release on a less stable
[release channel](./catalog.md#release-channels).

## The Minimum Nginx UI Version

`min_nginx_ui_version` names the oldest Nginx UI release a plugin supports,
for example because it uses a host method or a slot added in that release:

```json [plugin.json]
"min_nginx_ui_version": "3.0.0"
```

A version without a pre-release part also accepts the pre-releases of that
version: a plugin that needs `3.0.0` runs on `3.0.0-beta.1`. Name a
pre-release, such as `3.0.0-rc.2`, to require at least that one.

It is advisory. Nginx UI shows it and may refuse to enable a plugin that
needs a newer release, but it is not part of the protocol, and a plugin should
still check for optional features it uses. In a browser bundle, feature-detect
optional members of the runtime, such as `registry.loadChunk`, rather than
relying on a version.

## Breaking Changes in the Browser Runtime {#breaking-changes-in-the-browser-runtime}

Not every breaking change changes `api_version`. A bundle runs in the Nginx UI
page, and the host runtime is separate from the plugin protocol, so a change
that breaks an installed bundle without touching the server protocol keeps
`api_version` at `1`. Browser-runtime breaks are governed by
`min_nginx_ui_version` and by feature detection:

- `registry.coreHttp` of a plugin without approved `core_api` rejects every
  call except the `GET /dns_credentials` compatibility shortcut, and
  `window.NginxUI.shared.http` is removed. Migration: declare `core_api`, call
  `registry.coreHttp`, and remember that adding the permission during an
  update keeps the plugin stopped until the operator approves it.
- Static pages run in a sandbox with an opaque origin, and the
  `nginx-ui:token` message is removed. Migration: call the plugin through
  `nginx-ui:http`, target `location.origin`, check `event.source` and
  `event.origin`, and stop using host storage, cookies, the DOM, forms,
  popups or downloads.

Raise the plugin's major version for such a break, even though `api_version`
does not change. Set `min_nginx_ui_version` to the first release that enforces
the break; that release is named when it is published. An older host may still
expose `window.NginxUI.shared.http` and answer `nginx-ui:token`, so the absence
of a member cannot be relied on for backwards feature detection: detect the
new behavior positively, and do not assume the old behavior is gone on a host
below `min_nginx_ui_version`.
