#!/usr/bin/env bash
# Builds each test app with a builder and checks that the image works.
#
#   integration/run.sh [case ...]        (default: every case)
#
#   BUILDER   builder image (default: the one `make builder` creates for the daemon's arch)
#   PLATFORM  e.g. linux/amd64. pack can't keep a foreign-arch image locally, so this also needs
#   REGISTRY  e.g. localhost:5005; images are pushed there and pulled to run
#
# Cases:
#   hello           build samples/hello-service, call it, rebuild and expect the Central cache reused
#   project-path    BP_BALLERINA_PROJECT_PATH and BP_BALLERINA_INCLUDE_FILES
#   counting-words  scheduled job + file listener writing to a mounted /workspace/data (needs internet)
#   bi-build        build-only: wso2/ org package, remoteManagement build option. It can't start
#                   without an ICP server, because the ICP bridge holds up startup until it connects
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
arch="$(docker info --format '{{.Architecture}}' | sed -e 's/x86_64/amd64/' -e 's/aarch64/arm64/')"
builder="${BUILDER:-ballerina-buildpacks/builder:noble-${arch}}"
platform="${PLATFORM:-}"
registry="${REGISTRY:-}"
if [[ -n "${platform}" && -z "${registry}" ]]; then
  echo "PLATFORM needs REGISTRY: pack can't store a foreign-arch image in the local daemon" >&2
  exit 2
fi

logs="$(mktemp -d)"
# Everything the cases create is named ${prefix}*, so cleanup can find it from any subshell and
# leaves another run's containers, images and cache volumes alone.
prefix="bp-it-$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')-"
cleanup() {
  docker ps -aq --filter "name=^${prefix}" | xargs docker rm -f >/dev/null 2>&1 || true
  docker images --format '{{.Repository}}' | grep -E "(^|/)${prefix}" | sort -u |
    xargs docker rmi -f >/dev/null 2>&1 || true
  docker volume ls -q --filter "name=^${prefix}" | xargs docker volume rm -f >/dev/null 2>&1 || true
  rm -rf "${logs}"
}
trap cleanup EXIT

say() { printf '\n> %s\n' "$*"; }
# fail exits the case's subshell (or the command substitution it runs in).
fail() { printf '  %s\n' "$*" >&2; exit 1; }

# build <name> <path> [pack args...]: builds the app and prints the image reference.
# The build log is kept in ${logs}/<name>.log; it is printed if the build fails.
build() {
  local name="$1" path="$2"; shift 2
  local image="${prefix}${name}"
  local args=(--builder "${builder}" --path "${path}" --trust-builder --pull-policy if-not-present)
  # Cache volumes are named after the case, so a rebuild of the same case reuses them.
  # pack takes one cache type per --cache.
  args+=(
    --cache "type=build;format=volume;name=${prefix}${name}-build"
    --cache "type=launch;format=volume;name=${prefix}${name}-launch"
  )
  if [[ -n "${registry}" ]]; then
    image="${registry}/${prefix}${name}"
    args+=(--publish --network host)
  fi
  if [[ -n "${platform}" ]]; then args+=(--platform "${platform}"); fi
  if ! pack build "${image}" "${args[@]}" "$@" >"${logs}/${name}.log" 2>&1; then
    cat "${logs}/${name}.log" >&2
    fail "pack build ${name}"
  fi
  echo "${image}"
}

# start <name> <image> <port> [docker args...]: runs the image and prints the host port.
start() {
  local name="$1" image="$2" port="$3"; shift 3
  local container="${prefix}${name}"
  local args=(-d --name "${container}" -p "127.0.0.1::${port}")
  if [[ -n "${platform}" ]]; then args+=(--platform "${platform}"); fi
  docker run "${args[@]}" "$@" "${image}" >/dev/null || fail "docker run ${name}"
  docker port "${container}" "${port}/tcp" | head -1 | sed 's/.*://'
}

# expect_http <url> <text> [seconds]: waits until a GET of url returns a body containing text.
expect_http() {
  local url="$1" want="$2" deadline=$((SECONDS + ${3:-90})) body=""
  while ((SECONDS < deadline)); do
    body="$(curl -fsS -m 5 "${url}" 2>/dev/null || true)"
    [[ "${body}" == *"${want}"* ]] && return 0
    sleep 2
  done
  fail "${url} did not return '${want}' (last body: '${body}')"
}

# label <image> <key>: prints an image label, from the registry when REGISTRY is set.
label() {
  if [[ -n "${registry}" ]]; then
    docker buildx imagetools inspect "$1" --format "{{ index .Image.Config.Labels \"$2\" }}"
  else
    docker image inspect "$1" --format "{{ index .Config.Labels \"$2\" }}"
  fi
}

case_hello() {
  local image port
  image="$(build hello "${root}/samples/hello-service")"
  port="$(start hello "${image}" 9090)"
  expect_http "http://127.0.0.1:${port}/hello?name=it" "Hello, it!"

  build hello "${root}/samples/hello-service" >/dev/null
  grep -q "Reusing cached Ballerina Central packages" "${logs}/hello.log" ||
    fail "second build did not reuse the Central cache"
  grep -q "pulled from central" "${logs}/hello.log" &&
    fail "second build downloaded packages from Central again"
  return 0
}

case_project_path() {
  local image
  image="$(build project-path "${root}/samples" \
    --env BP_BALLERINA_PROJECT_PATH=hello-service \
    --env 'BP_BALLERINA_INCLUDE_FILES=Ballerina.toml:missing/**')"
  grep -q 'pattern "missing/\*\*" matched no files' "${logs}/project-path.log" ||
    fail "no warning for a pattern that matched nothing"
  docker run --rm ${platform:+--platform "${platform}"} --entrypoint sh "${image}" \
    -c 'test -f /workspace/Ballerina.toml && test ! -e /workspace/main.bal' ||
    fail "/workspace should hold only the included Ballerina.toml"
}

case_counting_words() {
  local image port container="${prefix}counting-words" deadline
  image="$(build counting-words "${root}/integration/apps/counting_words")"
  # The app writes data/ at runtime. Files in the image belong to the build user and are
  # read-only for the run user, so the writable directory is mounted.
  port="$(start counting-words "${image}" 8978 --tmpfs /workspace/data:mode=1777)"
  deadline=$((SECONDS + 60))
  until curl -fsS -m 5 -X POST "http://127.0.0.1:${port}/start" >/dev/null 2>&1; do
    ((SECONDS < deadline)) || fail "POST /start never succeeded"
    sleep 2
  done
  deadline=$((SECONDS + 60))
  until docker exec "${container}" test -s /workspace/data/wordcounts.txt; do
    if ((SECONDS >= deadline)); then
      docker logs "${container}" 2>&1 | tail -20 >&2
      fail "the job and file listener wrote nothing to data/ (the job calls icanhazdadjoke.com)"
    fi
    sleep 2
  done
  curl -fsS -m 5 -X POST "http://127.0.0.1:${port}/stop" >/dev/null
}

case_bi_build() {
  local image name
  image="$(build bi-build "${root}/integration/apps/sample_bi_service")"
  grep -q "wso2/icp.runtime.bridge" "${logs}/bi-build.log" ||
    fail "expected wso2/icp.runtime.bridge to be resolved from Central"
  name="$(label "${image}" io.ballerina.package.name)"
  [[ "${name}" == "sample_bi_service" ]] || fail "package label is '${name}'"
}

all=(hello project-path counting-words bi-build)
cases=("$@")
[[ ${#cases[@]} -eq 0 ]] && cases=("${all[@]}")

echo "builder: ${builder}${platform:+, platform: ${platform}}${registry:+, registry: ${registry}}"
failed=()
for c in "${cases[@]}"; do
  say "${c}"
  start_time=${SECONDS}
  # set -e is ignored inside an if condition, so run the case as a plain statement.
  set +e
  ( set -e; "case_${c//-/_}" )
  rc=$?
  set -e
  if [[ ${rc} -eq 0 ]]; then
    echo "PASS ${c} ($((SECONDS - start_time))s)"
  else
    echo "FAIL ${c} ($((SECONDS - start_time))s)"
    failed+=("${c}")
  fi
done

if [[ ${#failed[@]} -gt 0 ]]; then
  printf '\nFailed: %s\n' "${failed[*]}"
  exit 1
fi
printf '\nAll %d cases passed\n' "${#cases[@]}"
