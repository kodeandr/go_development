#!/bin/sh
set -eu
psql --set=ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" \
  --set=auth_password="$AUTH_DB_PASSWORD" --set=ledger_password="$LEDGER_DB_PASSWORD" <<'SQL'
CREATE ROLE cashcraft_auth LOGIN PASSWORD :'auth_password';
CREATE ROLE cashcraft_ledger LOGIN PASSWORD :'ledger_password';
SQL
