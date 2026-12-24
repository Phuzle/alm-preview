#!/usr/bin/env bash
# The on_attach / on_detach idea: add or remove a consumer preview's URL on the
# shared Keycloak's client through the admin API. Uses only curl + jq, and the
# backchannel-free public address (run on the host).
#   attach.sh add    https://a.demo.localhost [client]
#   attach.sh remove https://a.demo.localhost [client]
set -euo pipefail
op=$1 url=$2 client=${3:-demo-app}
kc=${KC_URL:-https://sso.localhost}
tok=$(curl -fsS "$kc/realms/master/protocol/openid-connect/token" \
  -d grant_type=password -d client_id=admin-cli -d username=admin -d password=admin | jq -r .access_token)
api="$kc/admin/realms/demo/clients"
id=$(curl -fsS -H "authorization: Bearer $tok" "$api?clientId=$client" | jq -r '.[0].id')
cur=$(curl -fsS -H "authorization: Bearer $tok" "$api/$id")
case $op in
  add)    new=$(jq --arg r "$url/*" --arg o "$url" '.redirectUris=((.redirectUris+[$r])|unique) | .webOrigins=((.webOrigins+[$o])|unique)' <<<"$cur") ;;
  remove) new=$(jq --arg r "$url/*" --arg o "$url" '.redirectUris-=[$r] | .webOrigins-=[$o]' <<<"$cur") ;;
  *) echo "usage: $0 add|remove URL [client]" >&2; exit 2 ;;
esac
curl -fsS -X PUT -H "authorization: Bearer $tok" -H 'content-type: application/json' "$api/$id" -d "$new"
curl -fsS -H "authorization: Bearer $tok" "$api/$id" | jq -c '{clientId, redirectUris, webOrigins}'
