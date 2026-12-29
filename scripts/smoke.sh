#!/usr/bin/env bash
# Looks at a site from outside, as a visitor does: smoke.sh rehearsal.example.com v0.1.0
# shellcheck disable=SC2329 # "check" calls the functions
set -euo pipefail
site="${1:?name the site}"
version="${2:?name the version}"
failed=0

check() { # what we want, then a command that must work
  local what="$1"
  shift
  if "$@" >/dev/null 2>&1; then
    echo "ok      $what"
  else
    echo "FAILED  $what"
    failed=1
  fi
}
get() { curl --silent --show-error --max-time 15 --retry 3 --retry-connrefused "$@"; }
status() { [ "$(get --output /dev/null --write-out '%{http_code}' "$2")" = "$1" ]; }
contains() { get "$2" | grep --fixed-strings "$1"; }
redirects() { get --output /dev/null --write-out '%{redirect_url}' "http://$site/" | grep "^https://"; }
header() { get --head "https://$site/" | grep --ignore-case "^$1:"; }

check "the API runs $version" contains "\"$version\"" "https://$site/api/v1/system"
check "the console opens" contains '<div id="root">' "https://$site/"
check "a page inside the console opens" status 200 "https://$site/projects"
check "HTTP leads to HTTPS" redirects
check "nobody sees rehearsals without signing in" status 401 "https://$site/api/v1/rehearsals"
check "browsers must use HTTPS" header Strict-Transport-Security
check "other sites cannot show ours in a frame" header Content-Security-Policy
exit "$failed"
