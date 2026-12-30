#!/usr/bin/env bash
# Every check that a commit must pass. Jenkins runs them (see Jenkinsfile), and you can
# run them too:
#   ci.sh prepare              get the dependencies
#   ci.sh go                   style, unit tests and programs in Go
#   ci.sh web                  style, types, tests and build of the console
#   ci.sh generated            is the generated code up to date?
#   ci.sh files                scripts and Terraform
#   ci.sh secrets              is there a secret anywhere in the history?
#   ci.sh vulnerabilities      known problems in our libraries
#   ci.sh integration          real rehearsals, with Docker and a database
#   ci.sh images VERSION       build the images for the server
#   ci.sh scan VERSION         known problems in the images
#   ci.sh push VERSION         upload the images
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p reports
prefix=ghcr.io/chaitanya-nk/migration-rehearsal
services=(api worker migrate console)
stacks=(infra/dev infra/prod)

version() {
  if [[ ! "${1:-}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[a-z0-9.]+)?$ ]]; then
    echo "A version looks like v0.1.0, and not like \"${1:-}\"." >&2
    return 1
  fi
}

go_tests() { # name, then arguments for go test
  local name="$1"
  shift
  # Go stops everything after 10 minutes, and a laptop with other work needs longer.
  go run gotest.tools/gotestsum@v1.13.0 --format testname --junitfile "reports/$name.xml" \
    --jsonfile "reports/$name.json" -- -race -count=1 -timeout 30m "$@"
}

# real_rehearsals gives a few failed tests a second chance. They measure how long a lock
# takes, and a busy machine can make any lock slow. A real mistake fails twice.
real_rehearsals() {
  go_tests integration ./test/... && return
  local failed
  mapfile -t failed < <(jq -r 'select(.Action == "fail" and .Test) | .Test | split("/")[0]' reports/integration.json | sort -u)
  if [ "${#failed[@]}" -eq 0 ] || [ "${#failed[@]}" -gt 3 ]; then
    return 1
  fi
  echo "These run once more: ${failed[*]}"
  go_tests integration-again -run "^($(IFS='|' && echo "${failed[*]}"))\$" ./test/... || return 1
  # Jenkins would still count the first try, so its report gets another name.
  mv reports/integration.xml reports/integration-first-try.txt
}

integration() {
  local container=rehearsal-ci-postgres host="${CI_DOCKER_HOST:-localhost}" port="${CI_DB_PORT:-55499}"
  # shellcheck disable=SC2064 # the name is known now
  trap "docker rm --force --volumes $container >/dev/null 2>&1 || true" EXIT
  docker rm --force --volumes "$container" >/dev/null 2>&1 || true
  docker run --detach --name "$container" --publish "$port:5432" \
    --env POSTGRES_USER=rehearsal --env POSTGRES_PASSWORD=rehearsal postgres:17 >/dev/null
  # While it sets itself up, it answers on its socket but not on its port.
  for _ in $(seq 60); do
    docker exec "$container" pg_isready --quiet --host 127.0.0.1 --username rehearsal && break
    sleep 1
  done
  CI=true TEST_DATABASE_URL="postgres://rehearsal:rehearsal@$host:$port/rehearsal?sslmode=disable" \
    real_rehearsals
}

case "${1:-}" in
  prepare)
    docker version --format 'Docker {{.Server.Version}}' # better now than after 20 minutes
    go mod download
    pnpm install --frozen-lockfile
    ;;
  go)
    go mod tidy -diff
    go mod verify
    golangci-lint run
    mapfile -t packages < <(go list ./... | grep -v /test/)
    go_tests unit "${packages[@]}"
    make build-go
    ;;
  web)
    pnpm format:check
    pnpm lint
    pnpm typecheck
    pnpm --filter @rehearsal/console test --reporter=default --reporter=junit --outputFile="$PWD/reports/web.xml"
    pnpm build
    ;;
  generated)
    make generate
    git diff --exit-code
    ;;
  files)
    git ls-files -z '*.sh' | xargs -0 shellcheck -x
    for stack in "${stacks[@]}"; do
      terraform -chdir="$stack" fmt -check -diff
      terraform -chdir="$stack" init -backend=false -input=false -lockfile=readonly
      terraform -chdir="$stack" validate
    done
    ;;
  secrets) gitleaks git --redact --verbose . ;;
  vulnerabilities)
    go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
    pnpm audit --prod --audit-level high
    ;;
  integration) integration ;;
  images)
    version "${2:-}"
    commit="${COMMIT:-$(git rev-parse HEAD)}"
    built_at="${BUILT_AT:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
    for service in "${services[@]}"; do
      file=go.Dockerfile
      [ "$service" != console ] || file=console.Dockerfile
      # The build's identity: Jenkins sets COMMIT, BUILT_AT and RELEASE_BUILD; elsewhere Git and
      # the clock fill them in. The Go services report them at /api/v1/system.
      docker build --platform linux/arm64 --file "deploy/docker/$file" --tag "$prefix/$service:$2" \
        --build-arg "SERVICE=$service" --build-arg "VERSION=$2" \
        --build-arg "COMMIT=$commit" --build-arg "BUILT_AT=$built_at" \
        --build-arg "RELEASE_BUILD=${RELEASE_BUILD:-}" \
        --label "org.opencontainers.image.source=https://github.com/Chaitanya-NK/migration-rehearsal" \
        --label "org.opencontainers.image.version=$2" \
        --label "org.opencontainers.image.revision=$commit" \
        --label "org.opencontainers.image.created=$built_at" .
    done
    ;;
  scan)
    version "${2:-}"
    for service in "${services[@]}"; do
      image="$prefix/$service:$2"
      # It shows everything serious, and fails if something critical has a fix.
      trivy image --quiet --ignore-unfixed --severity HIGH,CRITICAL "$image"
      trivy image --quiet --ignore-unfixed --severity CRITICAL --exit-code 1 --format json --output /dev/null "$image"
      trivy image --quiet --format cyclonedx --output "reports/$service.sbom.json" "$image"
    done
    ;;
  push)
    version "${2:-}"
    for service in "${services[@]}"; do
      docker push --quiet "$prefix/$service:$2"
      docker image rm "$prefix/$service:$2" >/dev/null
    done
    ;;
  *) sed -n '2,15s/^# \{0,1\}//p' "$0" && exit 1 ;;
esac
