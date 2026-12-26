#!/bin/sh

set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(dirname -- "$script_dir")
compose_file="$script_dir/docker-compose.yml"

version=${1:-${KEA_VERSION:-}}
if [ -z "$version" ]; then
	echo "usage: $0 <kea-version>" >&2
	exit 2
fi

KEA_DIGEST=$(jq -er --arg v "$version" '.[] | select(.version == $v).digest' "$script_dir/kea-matrix.json") || {
	echo "Kea $version is not in kea-matrix.json" >&2
	exit 2
}
export KEA_DIGEST

teardown() {
	KEA_VERSION="$version" docker compose --file "$compose_file" down --volumes --remove-orphans
}

trap teardown EXIT

echo "==> Kea $version: starting stack"
teardown
KEA_VERSION="$version" docker compose --file "$compose_file" up --detach --wait

echo "==> Kea $version: running acceptance tests"
make -C "$repo_root" testacc

echo "==> Kea $version: running subnet and class tests without a hosts database"
make -C "$repo_root" testacc-memfile
