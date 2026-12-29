#!/bin/sh
# Start one E2E target from the demo image, run the specs meant for it and
# remove the container again. CI runs the same script, see
# .github/workflows/e2e.yml.
#
#   sh e2e/scripts/run-target.sh demo       every spec, against the public demo setup
#   sh e2e/scripts/run-target.sh writable   the specs that change the target
#   sh e2e/scripts/run-target.sh consent    the marketplace prompt of a new installation
#
# Further arguments replace the specs of the target, e.g.
#   sh e2e/scripts/run-target.sh writable writable-config --headed
#
#   E2E_IMAGE   the image to start (default nginxui-demo-e2e:local)
#
# The report goes to e2e/playwright-report/<target>, traces and the container
# logs go to e2e/test-results/<target>.
set -eu

target="${1:-}"
[ $# -gt 0 ] && shift
image="${E2E_IMAGE:-nginxui-demo-e2e:local}"
container="nginxui-e2e-$target"

case "$target" in
    demo)
        port=18110
        specs=""
        environment=""
        ;;
    writable)
        port=18111
        specs="writable- https-certificate-recommendation marketplace-consent restricted-directives"
        environment="-e NGINX_UI_NODE_DEMO=false"
        ;;
    consent)
        port=18112
        specs="marketplace-consent"
        environment="-e NGINX_UI_NODE_DEMO=false -e NGINX_UI_PLUGIN_MARKETPLACE_CONSENT=pending"
        ;;
    *)
        echo "usage: $0 demo|writable|consent [playwright arguments]" >&2
        exit 2
        ;;
esac

cd "$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)"
results="test-results/$target"

finish() {
    status=$?
    trap - EXIT INT TERM
    mkdir -p "$results"
    docker logs "$container" > "$results/container.log" 2>&1 || true
    docker exec "$container" cat /var/log/nginx/demo-boot.log > "$results/nginx-ui.log" 2>&1 || true
    docker rm -f "$container" >/dev/null 2>&1 || true
    exit "$status"
}

# --cap-drop=ALL reproduces the capability set of Cloudflare Containers.
# shellcheck disable=SC2086 # word splitting is intended
docker run -d --name "$container" --cap-drop=ALL -p "127.0.0.1:$port:8080" $environment "$image" >/dev/null
trap finish EXIT INT TERM

waited=0
until curl --fail --silent "http://127.0.0.1:$port/healthz" >/dev/null; do
    waited=$((waited + 1))
    if [ "$waited" -ge 90 ]; then
        echo "$container did not become ready" >&2
        exit 1
    fi
    sleep 1
done

if [ $# -eq 0 ]; then
    # shellcheck disable=SC2086 # word splitting is intended
    set -- $specs
fi
E2E_BASE_URL="http://127.0.0.1:$port" E2E_CONTAINER="$container" \
    PLAYWRIGHT_HTML_OUTPUT_DIR="playwright-report/$target" \
    bunx playwright test --output "$results" "$@"
