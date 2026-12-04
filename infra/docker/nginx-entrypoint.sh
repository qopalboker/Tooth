#!/bin/sh
set -eu

case "${BITA_PUBLIC_DOMAIN:-}" in
    ''|*[!a-z0-9.-]*) printf '%s\n' 'Invalid BITA_PUBLIC_DOMAIN' >&2; exit 1 ;;
esac

envsubst '${BITA_PUBLIC_DOMAIN}' < /etc/nginx/bita-nginx.conf.template > /tmp/bita-nginx.conf
exec nginx -c /tmp/bita-nginx.conf -g 'daemon off;'
