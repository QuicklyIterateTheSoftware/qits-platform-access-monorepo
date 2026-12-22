#!/bin/sh
# One image, two applications: qits-deployments sets QITS_VARIANT=next for
# the one of .config/qits/deployments.next.yml, which is the Go service.
if [ "${QITS_VARIANT:-}" = next ]; then
  exec /work/qits mcp
fi
# Quarkus binds 127.0.0.1 outside dev mode, where nothing can reach it.
exec /work/qits-platform-access-mcp-service -Dquarkus.http.host=0.0.0.0 "$@"
