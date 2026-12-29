#!/usr/bin/env bash
# Everything that we do with the production server, from your own machine:
#   server.sh setup            prepare a new server
#   server.sh secrets          type in the secrets of production
#   server.sh key              give it a new key for AWS, and delete the old one
#   server.sh deploy v0.1.0    start a version, also an older one
#   server.sh back v0.1.0      leave this version, and start the one before
#   server.sh status           show what runs, and the newest backups
#   server.sh restore NAME     go back to a backup
# SERVER is a name from ~/.ssh/config, and is "rehearsal" by default.
set -euo pipefail
cd "$(dirname "$0")/.."
server="${SERVER:-rehearsal}"
folder=/opt/rehearsal
# shellcheck disable=SC2029 # our own values may go into the command
remote() { ssh "${options[@]}" "$server" "$@"; }

options=()
if [ -n "${SERVER_KEY:-}" ]; then # Jenkins brings its own key, and trusts only our server
  options=(-i "$SERVER_KEY" -o IdentitiesOnly=yes -o BatchMode=yes
    -o StrictHostKeyChecking=yes -o "UserKnownHostsFile=deploy/server/known_hosts")
fi

copy_files() {
  local arch
  case "$(remote uname -m)" in
    aarch64) arch=arm64 ;;
    x86_64) arch=amd64 ;;
    *) echo "This server has a processor that we do not support." >&2 && return 1 ;;
  esac
  local work
  work="$(mktemp -d)"
  mkdir "$work/bin"
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags "-s -w" -o "$work/bin/" ./cmd/secrets ./cmd/backup
  cp deploy/server/{prod.env,up.sh,backup.sh} deploy/compose/compose.prod.yaml scripts/restore.sh "$work/"
  # A program that runs cannot be overwritten, but it can be replaced.
  (cd "$work" && tar -c bin/* ./*.*) | remote "tar -C $folder -x --unlink-first --no-same-owner"
  rm -rf "$work"
}

# secret asks for one value. Nothing appears on the screen, and Enter keeps the old one.
secret() {
  local value
  read -rsp "$1 ($2): " value
  echo
  if [ -n "$value" ]; then
    export "$1=$value"
    names+=("$1")
  fi
}

enter_secrets() {
  # An administrator does this. The server can only read them.
  export REHEARSAL_SECRET_ID=rehearsal/prod REHEARSAL_AWS_PROFILE="${ADMIN_PROFILE:-atrium-infra}"
  local names=() have file
  have="$(bin/secrets list)"
  echo "Press Enter to keep a value that is there already. There are now: $(tr '\n' ' ' <<<"${have:-none}")"
  secret GITHUB_CLIENT_ID "of the GitHub App for production"
  secret GITHUB_CLIENT_SECRET "of the same app"
  read -rp "GITHUB_PRIVATE_KEY (path of the .pem file): " file
  if [ -n "$file" ]; then
    GITHUB_PRIVATE_KEY="$(cat "${file/#\~/$HOME}")"
    export GITHUB_PRIVATE_KEY
    names+=(GITHUB_PRIVATE_KEY)
  fi
  secret SIGN_IN_ALLOWED "GitHub logins that may sign in, separated by commas"
  secret GHCR_TOKEN "a GitHub token that can read packages"
  if ! grep -qx POSTGRES_PASSWORD <<<"$have"; then # the database keeps its first one
    POSTGRES_PASSWORD="$(openssl rand -hex 24)"
    export POSTGRES_PASSWORD
    names+=(POSTGRES_PASSWORD)
  fi
  if [ "${#names[@]}" -gt 0 ]; then
    bin/secrets push "${names[@]}"
  fi
}

new_key() {
  # An administrator does this, and not the role for every day.
  local aws=(aws --profile "${ADMIN_PROFILE:-atrium-infra}" --region "$REHEARSAL_AWS_REGION")
  export AWS_CONFIG_FILE="$REHEARSAL_AWS_CONFIG_FILE"
  local user=rehearsal-server account
  account="$("${aws[@]}" sts get-caller-identity --query Account --output text)"
  if [ "$account" != "$REHEARSAL_AWS_ACCOUNT" ]; then
    echo "This is the AWS account $account, and not $REHEARSAL_AWS_ACCOUNT." >&2
    return 1
  fi
  local old id secret
  old="$("${aws[@]}" iam list-access-keys --user-name "$user" --query 'AccessKeyMetadata[].AccessKeyId' --output text)"
  if [ "$(wc -w <<<"$old")" -gt 1 ]; then
    echo "$user has two keys already. Delete the one that nobody uses, and try again." >&2
    return 1
  fi
  read -r id secret < <("${aws[@]}" iam create-access-key --user-name "$user" --query 'AccessKey.[AccessKeyId,SecretAccessKey]' --output text)
  # The secret goes straight to the server, and never onto the screen or a disk here.
  remote "cat > /etc/rehearsal/aws" <<FILE
[profile key]
aws_access_key_id = $id
aws_secret_access_key = $secret

[profile rehearsal]
role_arn = arn:aws:iam::$account:role/rehearsal-prod
source_profile = key
region = $REHEARSAL_AWS_REGION
FILE
  echo "The server has the new key $id."
  if [ -n "$old" ]; then
    "${aws[@]}" iam delete-access-key --user-name "$user" --access-key-id "$old"
    echo "The old key $old is deleted."
  fi
}

case "${1:-}" in
  setup)
    remote "cat > /tmp/setup.sh && sudo bash /tmp/setup.sh \"\$USER\"; result=\$?; rm /tmp/setup.sh; exit \$result" < deploy/server/setup.sh
    ;;
  secrets) enter_secrets ;;
  key) new_key ;;
  deploy)
    version="${2:?name a version, such as VERSION=v0.1.0}"
    if [[ ! "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
      echo "A version looks like v0.1.0, and not like $version." >&2
      exit 1
    fi
    copy_files
    remote "$folder/up.sh $version"
    ;;
  back)
    bad="${2:?name the version that does not work}"
    remote "cd $folder && if [ \"\$(cat version 2>/dev/null)\" = '$bad' ]; then good=previous; else good=version; fi
      if [ ! -e \$good ]; then echo 'There is no version before this one.' >&2; exit 1; fi
      ./up.sh \"\$(cat \$good)\""
    ;;
  status)
    remote "cd $folder && echo \"Version: \$(cat version 2>/dev/null || echo none)\"; docker ps --all --filter name=^rehearsal- --format 'table {{.Names}}\t{{.Status}}'; df -h / | tail -1 | awk '{print \"Disk: \" \$5 \" used\"}'; echo Backups:; set -a; . ./prod.env; bin/backup list | head -5"
    ;;
  restore)
    name="${2:?name a backup, or latest}"
    if [[ ! "$name" =~ ^(latest|[0-9TZ:-]+)$ ]]; then
      echo "Take the name from the list of backups." >&2
      exit 1
    fi
    remote "cd $folder && (set -a && . ./prod.env && ./restore.sh $name) && ./up.sh \"\$(cat version)\""
    ;;
  *) sed -n '2,10s/^# \{0,1\}//p' "$0" && exit 1 ;;
esac
