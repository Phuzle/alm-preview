#!/bin/sh
# on_attach / on_detach hook for a shared Keycloak: adds or removes a consumer
# preview's URL (PV_CONSUMER_URL/* as a redirect URI, and its origin) on one
# client through Keycloak's admin API. Safe to run twice.
#
#   keycloak-redirects.sh add|remove
#
# preview sets PV_SHARED_URL (this Keycloak), PV_CONSUMER_URL and PV_ALM_CA.
# KC_REALM, KC_CLIENT, KC_ADMIN and KC_ADMIN_PASSWORD override the defaults.
# Needs curl and jq on the host.
set -eu
op=$1
kc=${PV_SHARED_URL:?run by alm-preview}
url=${PV_CONSUMER_URL:?run by alm-preview}
realm=${KC_REALM:-demo} client=${KC_CLIENT:-demo-app}
ca=""
[ -n "${PV_ALM_CA:-}" ] && ca="--cacert $PV_ALM_CA"

# The admin API may lag a moment behind the health check.
i=0
until tok=$(curl -fsS $ca "$kc/realms/master/protocol/openid-connect/token" \
    -d grant_type=password -d client_id=admin-cli \
    -d "username=${KC_ADMIN:-admin}" -d "password=${KC_ADMIN_PASSWORD:-admin}" | jq -er .access_token); do
  i=$((i + 1)); [ $i -ge 15 ] && { echo "no admin token from $kc" >&2; exit 1; }
  sleep 2
done
api="$kc/admin/realms/$realm/clients"
id=$(curl -fsS $ca -H "authorization: Bearer $tok" "$api?clientId=$client" | jq -er '.[0].id')
cur=$(curl -fsS $ca -H "authorization: Bearer $tok" "$api/$id")
case $op in
  add)    new=$(printf '%s' "$cur" | jq --arg r "$url/*" --arg o "$url" '.redirectUris=((.redirectUris+[$r])|unique) | .webOrigins=((.webOrigins+[$o])|unique)') ;;
  remove) new=$(printf '%s' "$cur" | jq --arg r "$url/*" --arg o "$url" '.redirectUris-=[$r] | .webOrigins-=[$o]') ;;
  *) echo "usage: $0 add|remove" >&2; exit 2 ;;
esac
curl -fsS $ca -X PUT -H "authorization: Bearer $tok" -H 'content-type: application/json' "$api/$id" -d "$new"
echo "$op $url/* on $client in $realm"
