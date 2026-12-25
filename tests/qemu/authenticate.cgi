#!/bin/sh
# Synthetic identities in the isolated guest. The DSM SDK independently checks app permission.
[ -e /synowg-lab ] && [ "$(id -u)" = 102 ] || exit 1
case "$HTTP_COOKIE" in
    id=test-admin-a|id=test-admin-b) echo labadmin ;;
    id=test-user) echo labuser ;;
    id=test-denied) echo labdenied ;;
    *) exit 1 ;;
esac
