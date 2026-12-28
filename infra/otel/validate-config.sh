#!/usr/bin/env bash
# Validate the collector config with the collector image that config/deploy.yml runs.
set -euo pipefail
cd "$(dirname "$0")/../.."

image=$(grep -o 'otel/opentelemetry-collector-contrib:[^ ]*' config/deploy.yml)
config=/etc/otelcol-contrib/config.yaml

docker run --rm \
  --env HONEYCOMB_API_KEY=dummy \
  --volume "$PWD/infra/otel/otel-collector-config.yaml:$config:ro" \
  "$image" validate --config="$config"
echo "Collector config is valid for $image"
