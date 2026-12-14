#!/usr/bin/env bash
# Compiles the buildpacks for one architecture into out/<arch>/ and creates a local builder.
#
#   scripts/package.sh [amd64|arm64]     (default: the Docker daemon's architecture)
#
# pack can only store a builder for the daemon's own architecture locally. To build for the other
# one, set PUBLISH=true and BUILDER_IMAGE to a registry reference, e.g. localhost:5005/builder.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
arch="${1:-$(docker info --format '{{.Architecture}}' | sed -e 's/x86_64/amd64/' -e 's/aarch64/arm64/')}"
out="${root}/out/${arch}"
builder="${BUILDER_IMAGE:-ballerina-buildpacks/builder:noble-${arch}}"

rm -rf "${out}"
mkdir -p "${out}"

for bp in jre distribution build; do
  echo "> Compiling ${bp} for linux/${arch}"
  mkdir -p "${out}/${bp}/bin"
  (cd "${root}" && CGO_ENABLED=0 GOOS=linux GOARCH="${arch}" \
    go build -trimpath -ldflags="-s -w" -o "${out}/${bp}/bin/main" "./buildpacks/${bp}/cmd/main")
  ln -s main "${out}/${bp}/bin/build"
  ln -s main "${out}/${bp}/bin/detect"
  cp "${root}/buildpacks/${bp}/buildpack.toml" "${out}/${bp}/"
done

# The jre buildpack's exec.d programs, which run in the application container.
echo "> Compiling the jre helper for linux/${arch}"
(cd "${root}" && CGO_ENABLED=0 GOOS=linux GOARCH="${arch}" \
  go build -trimpath -ldflags="-s -w" -o "${out}/jre/bin/helper" ./buildpacks/jre/cmd/helper)

mkdir -p "${out}/ballerina"
cp "${root}/buildpacks/ballerina/buildpack.toml" "${out}/ballerina/"
sed "s/\"ARCH\"/\"${arch}\"/" "${root}/builders/noble/builder.toml" > "${out}/builder.toml"

echo "> Creating builder ${builder}"
publish=()
if [[ "${PUBLISH:-false}" == "true" ]]; then
  publish=(--publish)
fi
pack builder create "${builder}" --config "${out}/builder.toml" --target "linux/${arch}" ${publish[@]+"${publish[@]}"}
