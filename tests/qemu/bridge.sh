#!/bin/bash
# This file is sourced only inside the lab. The second UART transports CGI requests
# from the browser test, with fixed synthetic identities. It never executes received code.
[[ -e /synowg-lab && -c /dev/ttyS1 ]] || exit 1
exec 3<>/dev/ttyS1
stty 115200 raw -echo <&3

browser_page() {
    local stage=$1 server_key=${2:--} op who method asset body
    local HTTP_COOKIE QUERY_STRING REQUEST_URI REQUEST_METHOD CONTENT_LENGTH
    export HTTP_COOKIE QUERY_STRING REQUEST_URI REQUEST_METHOD CONTENT_LENGTH
    echo "SYNOWG TEST browser $stage ready"
    echo "READY $stage $server_key" >&3
    while read -r -t 55 op who method asset body <&3; do
        case "$op" in
            done) echo OK >&3; return ;;
            pair)
                [[ $stage == configure && $who =~ ^[A-Za-z0-9+/]{43}=$ ]] || exit 1
                echo "$who" > /volume/client.pub
                peer wg set wgserver peer "$who" allowed-ips 10.77.0.2/32,192.168.54.0/24
                echo OK >&3
                continue
                ;;
            inbound)
                [[ $stage == configure && $who =~ ^[0-9]{1,5}$ ]] || exit 1
                [[ $(wg show wg0 listen-port) == "$who" ]] || exit 1
                [[ $(wg show wg0 endpoints | awk '{print $2}') == '(none)' ]] || exit 1
                peer wg set wgserver peer "$(cat /volume/client.pub)" endpoint "198.18.0.1:$who"
                peer ping -c 2 -W 4 10.77.0.2
                peer wg show wgserver latest-handshakes | awk '$2>0 {ok=1}END{exit !ok}'
                echo OK >&3
                continue
                ;;
            http) ;;
            *) exit 1 ;;
        esac
        case "$who" in
            a|b) HTTP_COOKIE=id=test-admin-$who ;;
            user) HTTP_COOKIE=id=test-user ;;
            expired) HTTP_COOKIE=id=expired ;;
            none) HTTP_COOKIE= ;;
            *) exit 1 ;;
        esac
        REQUEST_METHOD=$method
        REQUEST_URI=$SCRIPT_NAME
        QUERY_STRING=
        case "$asset" in
            app.css|app.js|i18n.js)
                QUERY_STRING=asset=$asset
                REQUEST_URI="$SCRIPT_NAME?$QUERY_STRING"
                ;;
            -) ;;
            *) exit 1 ;;
        esac
        : > /run/http.input
        if [[ "$method" == POST ]];then
            printf %s "$body" | base64 -d > /run/http.input
        fi
        CONTENT_LENGTH=$(wc -c < /run/http.input)
        su -s /bin/sh http -c /var/packages/SynoWG/target/ui/index.cgi < /run/http.input > /run/http.output
        if [[ $method == POST ]] && grep -iqE 'PrivateKey|PresharedKey' /run/http.output;then
            echo 'SYNOWG TEST sensitive CGI response'
            exit 1
        fi
        printf 'CGI ' >&3
        base64 -w 0 /run/http.output | tr -d '\n' >&3
        echo >&3
        rm -f /run/http.input /run/http.output
    done
    echo "SYNOWG TEST browser fixture timed out at $stage"
    exit 1
}
