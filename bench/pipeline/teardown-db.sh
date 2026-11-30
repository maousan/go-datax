#!/usr/bin/env bash
# Remove only the containers and volumes created by setup-db.sh.
set -euo pipefail

docker rm -f go-datax-etl-bench-mysql go-datax-etl-bench-pg >/dev/null 2>&1 || true
docker volume rm go-datax-etl-bench-mysql-data go-datax-etl-bench-pg-data >/dev/null 2>&1 || true
echo "benchmark databases removed"
