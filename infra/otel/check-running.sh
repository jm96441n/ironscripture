#!/usr/bin/env bash
# Fail, printing the logs, unless a container runs without restarting for a while.
# Uses the Docker daemon in DOCKER_HOST.
# Usage: check-running.sh <container> [seconds]
set -euo pipefail

container=$1
seconds=${2:-30}

state() {
  docker inspect --format '{{.State.Status}}, {{.RestartCount}} restarts, started {{.State.StartedAt}}' "$container"
}

before=$(state)
sleep "$seconds"
after=$(state)

echo "Before: $before"
echo "After:  $after"

# A container that is crash looping has the status "restarting" between attempts.
if [[ $after != running,* || $after != "$before" ]]; then
  echo "$container did not stay up for $seconds seconds. Its last logs:"
  docker logs --tail 100 "$container" 2>&1
  exit 1
fi
