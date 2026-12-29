#!/usr/bin/env bash
# Jenkins on your own machine:
#   jenkins.sh secrets    type in its secrets, or replace one
#   jenkins.sh up         start it, or apply new settings
#   jenkins.sh stop       stop it, and keep its data
#   jenkins.sh key        print the public key that the server must know
set -euo pipefail
cd "$(dirname "$0")/.."
export REHEARSAL_SECRET_ID=rehearsal/ci
secrets=(JENKINS_PASSWORD JENKINS_AGENT_KEY CI_GITHUB_USER CI_GITHUB_TOKEN DEPLOY_KEY)
if [[ "${1:-}" != with-* ]]; then
  unset "${secrets[@]}" # only the values in AWS count
fi

public_key() { # of a private key
  local file
  file="$(mktemp)"
  printf '%s\n' "$1" > "$file"
  ssh-keygen -y -f "$file" || return 1
  rm -f "$file"
}

new_key() {
  local folder
  folder="$(mktemp -d)"
  ssh-keygen -q -t ed25519 -N '' -C "$1" -f "$folder/key" || return 1
  cat "$folder/key"
  rm -rf "$folder"
}

enter_secrets() {
  local names=() have value
  have="$(bin/secrets list)"
  is_new() { ! grep -qx "$1" <<<"$have"; }

  echo "Nothing appears while you type a password or a token. Enter keeps the old value."
  read -rp "Your GitHub login: " value
  if [ -n "$value" ]; then
    export CI_GITHUB_USER="$value"
    names+=(CI_GITHUB_USER)
  fi
  read -rsp "The GitHub token for Jenkins: " value
  echo
  if [ -n "$value" ]; then
    export CI_GITHUB_TOKEN="$value"
    names+=(CI_GITHUB_TOKEN)
  fi
  read -rsp "A password for the user \"admin\" of Jenkins, with 12 characters or more: " value
  echo
  if [ -n "$value" ]; then
    if [ "${#value}" -lt 12 ]; then
      echo "This password is too short. Nothing is saved." >&2
      return 1
    fi
    export JENKINS_PASSWORD="$value"
    names+=(JENKINS_PASSWORD)
  fi
  if is_new JENKINS_AGENT_KEY; then
    JENKINS_AGENT_KEY="$(new_key jenkins-agent)"
    export JENKINS_AGENT_KEY
    names+=(JENKINS_AGENT_KEY)
  fi
  if is_new DEPLOY_KEY; then
    DEPLOY_KEY="$(new_key jenkins-deploy)"
    export DEPLOY_KEY
    names+=(DEPLOY_KEY)
  fi
  if [ "${#names[@]}" -gt 0 ]; then
    bin/secrets push "${names[@]}"
  fi
}

case "${1:-}" in
  secrets) enter_secrets ;;
  up) bin/secrets run -- scripts/jenkins.sh with-up ;;
  key) bin/secrets run -- scripts/jenkins.sh with-key ;;
  with-up)
    JENKINS_AGENT_PUBLIC_KEY="$(public_key "${JENKINS_AGENT_KEY:?run make jenkins-secrets first}")"
    export JENKINS_AGENT_PUBLIC_KEY
    docker compose -f deploy/jenkins/compose.yaml up --build --detach --remove-orphans
    echo "Jenkins starts at http://jenkins.localhost:${JENKINS_PORT:-18081}. The user is \"admin\"."
    ;;
  with-key) public_key "${DEPLOY_KEY:?run make jenkins-secrets first}" ;;
  stop)
    docker ps --quiet --filter label=com.docker.compose.project=rehearsal-jenkins | xargs --no-run-if-empty docker stop
    ;;
  *) sed -n '2,6s/^# \{0,1\}//p' "$0" && exit 1 ;;
esac
