#!/bin/zsh
# Sets Ask Shalom up on a Kevaso cluster you are the admin of, once:
#   1. the limited user "ask-shalom" (user.yaml, next to this file: read it first)
#   2. the Agent kind and the controller
#   3. that user's certificate, in ~/.kevaso/ask-shalom/CLUSTER/config.yaml: the file to add as a target
# Your own kvo config is not changed. Run again to update the controller or renew the certificate.
#
#   deploy/kevaso/setup-user.sh CLUSTER_FOLDER CONTROL_PLANE_HOST
#
# CLUSTER_FOLDER is kvoadm's. If the admin key and SSH key are in 1Password and not in the folder, name their
# items: ADMIN_KEY_ITEM, SSH_KEY_ITEM, and OP_VAULT. They are in a private temp folder only while this runs.
set -euo pipefail
[[ $# == 2 ]] || { sed -n '2,12p' "$0"; exit 2; }
DIR=${1:A}; HOST=$2; HERE=${0:A:h}; REPO=${HERE:h:h}
cluster=$(awk '/^cluster:/{print $2}' "$DIR/cluster.yaml" | tr -d '"')
server=$(awk '/^server:/{print $2}' "$DIR/cluster.yaml" | tr -d '"')
[[ -n $cluster && -n $server && -f $DIR/ca.crt ]] || { echo "$DIR isn't a kvoadm cluster folder"; exit 1; }
umask 077
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT INT TERM

key=$DIR/admin.key
if [[ -n ${ADMIN_KEY_ITEM:-} ]]; then
  key=$T/admin.key
  op document get "$ADMIN_KEY_ITEM" ${OP_VAULT:+--vault "$OP_VAULT"} --out-file "$key" --force >/dev/null
fi
ssh=()
if [[ -n ${SSH_KEY_ITEM:-} ]]; then
  op document get "$SSH_KEY_ITEM" ${OP_VAULT:+--vault "$OP_VAULT"} --out-file "$T/ssh" --force >/dev/null
  chmod 600 "$T/ssh"; ssh=(--ssh-key "$T/ssh")
fi
context() { # CA CERTIFICATE KEY
  printf 'current-context: %s\ncontexts:\n  %s:\n    server: %s\n    ca: %s\n    certificate: %s\n    key: %s\n' \
    "$cluster" "$cluster" "$server" "$1" "$2" "$3"
}
context "$DIR/ca.crt" "$DIR/admin.crt" "$key" > "$T/admin.yaml"

echo "1/3 The limited user, on $cluster"
KVO_CONFIG=$T/admin.yaml kvo apply -f "$HERE/user.yaml"

echo "2/3 The Agent kind and the controller"
cd "$REPO"
sh deploy/kevaso/build.sh >/dev/null
go build -o "$T/ask-shalom" ./cmd/ask-shalom
export ASK_SHALOM_CONFIG=$T/targets
"$T/ask-shalom" targets add "$cluster" --platform kevaso --config "$T/admin.yaml" --context "$cluster" >/dev/null
"$T/ask-shalom" targets install "$cluster"

echo "3/3 The user's certificate"
# The context is written first: kvoadm then only puts a certificate in it. Without one it would also make the
# user an editor of every namespace.
OUT=$HOME/.kevaso/ask-shalom/$cluster
mkdir -p "$OUT"
cp "$DIR/ca.crt" "$OUT/ca.crt"
context "$OUT/ca.crt" "$OUT/client.crt" "$OUT/client.key" > "$OUT/config.yaml"
KVO_CONFIG=$OUT/config.yaml kvoadm --cluster-dir "$DIR" users resign "$HOST" --name ask-shalom --kvo "${ssh[@]}"

echo
echo "Done. In Ask Shalom: Settings, Targets, Choose another file…, $OUT/config.yaml"
