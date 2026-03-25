#!/bin/bash
set -e

# Apply migrations in order
for f in /docker-entrypoint-initdb.d/migrations/*.sql; do
    echo "Applying $f"
    psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" -f "$f"
done
