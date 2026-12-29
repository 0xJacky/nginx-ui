# End-to-end tests

This directory is an isolated Playwright package. It drives the interface in a real browser against the demo image, `demo.Dockerfile`, and does not participate in the `app/` Bun workspace or change the frontend build. `acme/` holds a second suite that issues certificates from a test CA, see [acme/README.md](acme/README.md).

CI runs this suite on every pull request that touches the frontend, the backend or the specs, and on every such push to `dev` (`.github/workflows/e2e.yml`). A failed run uploads the report, traces, videos and container logs as the `e2e-report` artifact.

## Prerequisites

- Bun
- Docker with Linux/amd64 emulation available
- The repository frontend already built in `app/dist`, or network access so `cloudflare/build-binary.sh` can build it

Install the isolated dependencies and Chromium once:

```sh
cd e2e
bun install
bun run install:browser
```

## Build the image

From the repository root:

```sh
sh cloudflare/build-binary.sh
docker build --platform linux/amd64 -f demo.Dockerfile -t nginxui-demo-e2e:local \
  --build-arg TARGETOS=linux --build-arg TARGETARCH=amd64 .
```

## Run the suite

The specs need three setups of the same image. One script starts the container, runs the specs meant for it and removes it:

| Command | Target | Specs |
| --- | --- | --- |
| `sh e2e/scripts/run-target.sh demo` | The public demo: seeded data, most writes refused | All of them; those that need another target skip themselves with the reason |
| `sh e2e/scripts/run-target.sh writable` | The same data with `NGINX_UI_NODE_DEMO=false`, like a real installation | `writable-*`, which change configurations, sites, streams, users, backups and preferences, and the specs whose dialogs the demo never shows |
| `sh e2e/scripts/run-target.sh consent` | A writable installation where nobody has answered the marketplace prompt | `marketplace-consent` |

The prompt of a new installation cannot be closed without an answer and would get in the way of every other spec, so it has a target of its own.

Further arguments go to Playwright and replace the list of specs:

```sh
sh e2e/scripts/run-target.sh writable writable-config --headed
```

The report is written to `e2e/playwright-report/<target>/`. Failure traces, videos, screenshots and the logs of the container are under `e2e/test-results/<target>/`.

To run against something that is already up, set its address. The default is `http://127.0.0.1:18110` with `admin` / `admin`:

```sh
E2E_BASE_URL=https://demo.example.test E2E_USERNAME=admin E2E_PASSWORD=admin \
  bun run --cwd e2e test
```

Never point the `writable-*` specs at an installation you care about: they change its configuration and restore a backup over it.

## Write a spec

- A spec that changes the target is named `writable-*.spec.ts` and skips itself on the demo with `isDemoTarget`. Remove the leftovers of an aborted run before creating something, and clean up at the end.
- Check the outcome where it matters, not only the message on the page: read the file back through the API, or ask Nginx for the site.
- A server block in `conf.d` that listens on port 8080 needs a file name that sorts after `nginx-ui.conf`. The first server of a port answers for every unknown host, and that has to stay the interface.
- Wait for the content of a page before navigating on. A navigation is lost while the router still opens the previous page.
- `config-directory-sync.spec.ts` drops unsupported files into the container that `E2E_CONTAINER` names, which `run-target.sh` sets, and needs `openssl` on the host.
