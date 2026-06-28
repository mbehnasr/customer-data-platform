# Tilt dev environment: live-reload CDP services into the local k3d cluster.
#
# Data dependencies (Redpanda/ClickHouse/Postgres/Redis/MinIO) run via docker compose
# for fast iteration — start them with `task dev:deps` before `tilt up`.
#
# Prereqs: `task dev:cluster` to create the k3d cluster.

load('ext://ko', 'ko_build')

# Build the gateway with ko (no Dockerfile) and live-reload on source changes.
ko_build(
    'cdp-gateway',
    './cmd/gateway',
    deps=['cmd/gateway', 'internal'],
)

k8s_yaml('deploy/local/k8s/gateway.yaml')
k8s_resource('gateway', port_forwards='8080:8080')

# Future services (M1): processor, controlplane — add ko_build + k8s_yaml here.
