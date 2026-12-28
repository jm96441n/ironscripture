#!/usr/bin/env bash
# Validate the collector config with the collector image that docker-compose.yml runs.
set -euo pipefail
cd "$(dirname "$0")/.."

image=$(grep -o 'otel/opentelemetry-collector-contrib:[^ ]*' docker-compose.yml)
config=/etc/otelcol-contrib/config.yaml

docker run --rm \
  --env HONEYCOMB_API_KEY=dummy \
  --volume "$PWD/otel/otel-collector-config.yaml:$config:ro" \
  "$image" validate --config="$config"
echo "Collector config is valid for $image"
