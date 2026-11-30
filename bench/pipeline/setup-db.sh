#!/usr/bin/env bash
# Optional: start isolated MySQL/PostgreSQL containers for target B.
#
#   bash bench/pipeline/setup-db.sh
#   bash bench/pipeline/setup-db.sh --reset
#   bash bench/pipeline/setup-db.sh --no-schema
#
# Ports and container names are separate from the DataX baseline harness.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/../.." && pwd)"

MYSQL_CONTAINER=go-datax-etl-bench-mysql
MYSQL_VOLUME=go-datax-etl-bench-mysql-data
MYSQL_PORT=23306
PG_CONTAINER=go-datax-etl-bench-pg
PG_VOLUME=go-datax-etl-bench-pg-data
PG_PORT=25432

RESET=0
LOAD_SCHEMA=1
for arg in "$@"; do
  case "$arg" in
    --reset) RESET=1 ;;
    --no-schema) LOAD_SCHEMA=0 ;;
    *) echo "unknown argument: $arg" >&2; exit 2 ;;
  esac
done

if [[ "$RESET" -eq 1 ]]; then
  docker rm -f "$MYSQL_CONTAINER" "$PG_CONTAINER" >/dev/null 2>&1 || true
  docker volume rm "$MYSQL_VOLUME" "$PG_VOLUME" >/dev/null 2>&1 || true
fi

if ! docker inspect "$MYSQL_CONTAINER" >/dev/null 2>&1; then
  docker run -d --name "$MYSQL_CONTAINER" \
    -p "$MYSQL_PORT:3306" \
    -e MYSQL_ROOT_PASSWORD=benchpass \
    -e MYSQL_DATABASE=datax_bench \
    -v "$MYSQL_VOLUME:/var/lib/mysql" \
    --memory=4g --cpus=6 \
    mysql:8.0 \
    --local-infile=1 --innodb-buffer-pool-size=1G --max-connections=300
else
  docker start "$MYSQL_CONTAINER" >/dev/null
fi

if ! docker inspect "$PG_CONTAINER" >/dev/null 2>&1; then
  docker run -d --name "$PG_CONTAINER" \
    -p "$PG_PORT:5432" \
    -e POSTGRES_PASSWORD=benchpass \
    -e POSTGRES_DB=datax_bench \
    -v "$PG_VOLUME:/var/lib/postgresql/data" \
    --memory=4g --cpus=6 \
    postgres:16-alpine
else
  docker start "$PG_CONTAINER" >/dev/null
fi

echo "waiting for MySQL on 127.0.0.1:$MYSQL_PORT ..."
for _ in $(seq 1 180); do
  if docker exec -e MYSQL_PWD=benchpass "$MYSQL_CONTAINER" mysqladmin ping -uroot --silent >/dev/null 2>&1; then
    break
  fi
  sleep 2
done
docker exec -e MYSQL_PWD=benchpass "$MYSQL_CONTAINER" mysqladmin ping -uroot --silent >/dev/null

echo "waiting for PostgreSQL on 127.0.0.1:$PG_PORT ..."
for _ in $(seq 1 90); do
  if docker exec "$PG_CONTAINER" pg_isready -U postgres -d datax_bench >/dev/null 2>&1; then
    break
  fi
  sleep 2
done
docker exec "$PG_CONTAINER" pg_isready -U postgres -d datax_bench >/dev/null

if [[ "$LOAD_SCHEMA" -eq 1 ]]; then
  echo "generating the 1,000,000-row dataset ..."
  (cd "$ROOT_DIR" && go run ./bench/pipeline -generate-only -scenarios b)

  echo "loading MySQL schema and data ..."
  docker exec -i -e MYSQL_PWD=benchpass "$MYSQL_CONTAINER" \
    mysql -uroot datax_bench < "$SCRIPT_DIR/sql/mysql.sql"
  docker cp "$ROOT_DIR/bench/pipeline/data/rows-1000000.txt" \
    "$MYSQL_CONTAINER:/tmp/go-datax-etl-bench-rows.txt"
  docker exec -i -e MYSQL_PWD=benchpass "$MYSQL_CONTAINER" \
    mysql --local-infile=1 -uroot datax_bench <<'SQL'
SET SESSION sql_log_bin = 0;
LOAD DATA LOCAL INFILE '/tmp/go-datax-etl-bench-rows.txt'
INTO TABLE bench_source
FIELDS TERMINATED BY ','
LINES TERMINATED BY '\n'
(id, name, email, age, score, status, city, payload,
 created_at, updated_at, flag, note);
ANALYZE TABLE bench_source;
SQL

  echo "loading PostgreSQL destination schema ..."
  docker exec -i "$PG_CONTAINER" \
    psql -v ON_ERROR_STOP=1 -U postgres -d datax_bench < "$SCRIPT_DIR/sql/postgres.sql"

  docker exec -e MYSQL_PWD=benchpass "$MYSQL_CONTAINER" mysql -uroot -N -B datax_bench -e \
    "SELECT CONCAT('bench_source rows=', COUNT(*)) FROM bench_source;"
fi

cat <<EOF

databases ready:
  BENCH_MYSQL_JDBC=jdbc:mysql://127.0.0.1:$MYSQL_PORT/datax_bench
  BENCH_MYSQL_USER=root
  BENCH_MYSQL_PASSWORD=benchpass
  BENCH_POSTGRES_JDBC=jdbc:postgresql://127.0.0.1:$PG_PORT/datax_bench
  BENCH_POSTGRES_USER=postgres
  BENCH_POSTGRES_PASSWORD=benchpass
EOF
