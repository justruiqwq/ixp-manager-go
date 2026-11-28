#!/bin/bash
# Build a PHP 8.5 image with the extensions IXP Manager needs, run the real
# Laravel migrations against the local MariaDB and dump the resulting schema.
# This gives us the authoritative current schema (v5 baseline + all later
# migrations) which the SQL dump in database/schema/ does not reflect.
set -euo pipefail

TOOLS="$(cd "$(dirname "$0")" && pwd)"
REPO=${REPO:-/opt/ixpm/IXP-Manager}

echo "== building image =="
docker build -q -t ixp-php85 "$TOOLS" || { echo "BUILD FAILED"; exit 1; }

echo "== resetting database =="
mysql -uroot -e "DROP DATABASE IF EXISTS ixp; CREATE DATABASE ixp CHARACTER SET utf8 COLLATE utf8_unicode_ci; CREATE USER IF NOT EXISTS 'ixp'@'%' IDENTIFIED BY 'password'; GRANT ALL ON ixp.* TO 'ixp'@'%'; FLUSH PRIVILEGES;"

echo "== running composer install + migrations in container =="
docker run --rm --network host -v "$REPO":/var/www/ixp -w /var/www/ixp ixp-php85 bash -c '
set -e
export COMPOSER_ALLOW_SUPERUSER=1
php -m | grep -iE "pdo_mysql|^ds$" || { echo "missing ext"; exit 1; }
echo "-- composer install --"
composer install --no-interaction --no-progress --prefer-dist --no-scripts 2>&1 | tail -3
echo "-- env setup --"
cp -n .env.example .env || true
sed -i "s|^APP_URL=.*|APP_URL=http://127.0.0.1:8000|" .env
sed -i "s|^DB_HOST=.*|DB_HOST=127.0.0.1|" .env
sed -i "s|^DB_DATABASE=.*|DB_DATABASE=ixp|" .env
sed -i "s|^DB_USERNAME=.*|DB_USERNAME=ixp|" .env
sed -i "s|^DB_PASSWORD=.*|DB_PASSWORD=password|" .env
sed -i "s|^APP_ENV=.*|APP_ENV=testing|" .env || echo "APP_ENV=testing" >> .env
grep -q "^APP_ENV=" .env || echo "APP_ENV=testing" >> .env
grep -q "^IXP_PHPUNIT_RUNNING=" .env || echo "IXP_PHPUNIT_RUNNING=true" >> .env
php artisan key:generate --ansi
echo "-- migrate:fresh --"
php artisan migrate:fresh --force --seed 2>&1 | tail -40 || php artisan migrate:fresh --force 2>&1 | tail -40
echo "-- tables --"
php artisan db:show 2>/dev/null | head -5 || true
' || { echo "CONTAINER RUN FAILED"; exit 1; }

echo "== dumping schema =="
mysqldump -uroot --no-data --skip-comments --routines ixp > "$TOOLS/schema.sql"
echo "tables: $(grep -c 'CREATE TABLE' "$TOOLS/schema.sql")"
echo "== row counts after seed =="
mysql -uroot ixp -N -e "SELECT CONCAT(table_name, '=', table_rows) FROM information_schema.tables WHERE table_schema='ixp' AND table_rows>0 ORDER BY table_name" | tr '\n' ' '; echo
echo "DONE"
