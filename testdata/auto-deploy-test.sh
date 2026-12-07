#!/usr/bin/env bash
set -euo pipefail

src=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
realgit=$(command -v git)
export realgit
git init -q --bare --initial-branch=main "$scratch/origin.git"
git clone -q "$scratch/origin.git" "$scratch/upstream" 2>/dev/null
git -C "$scratch/upstream" config user.name 'Auto deploy test'
git -C "$scratch/upstream" config user.email 'auto-deploy@example.invalid'
printf 'release-1\n' > "$scratch/upstream/version"
git -C "$scratch/upstream" add version
git -C "$scratch/upstream" commit -qm initial
git -C "$scratch/upstream" push -q origin main
git clone -q --branch main --single-branch "$scratch/origin.git" "$scratch/live"
mkdir "$scratch/bin" "$scratch/install" "$scratch/runner"
cp "$src/deploy" "$src/auto-deploy" "$scratch/runner/"
export DEPLOY_BIN="$scratch/install/crossing-watch" DEPLOY_LOG="$scratch/restarts" DEPLOY_AUTO_FAILED_FILE="$scratch/failed"
export API_LOG="$scratch/api" API_RESPONSE="$scratch/ci.json" UPSTREAM="$scratch/upstream"
export PATH="$scratch/bin:$PATH" GO_BIN=mock-go
printf 'old\n' > "$DEPLOY_BIN"
: > "$DEPLOY_LOG"
: > "$API_LOG"

cat > "$scratch/bin/git" <<'MOCK'
#!/usr/bin/env bash
set -eu
if [[ $* == *'remote get-url origin' ]]; then
  echo 'https://github.com/leoleovich/crossing-watch.git'
else
  exec "$realgit" "$@"
fi
MOCK
cat > "$scratch/bin/curl" <<'MOCK'
#!/usr/bin/env bash
set -eu
if [[ $* == *'api.github.com/repos/leoleovich/crossing-watch/actions/workflows/ci.yml/runs' ]]; then
  [[ $* == *"head_sha=$EXPECTED_SHA"* && $* == *'branch=main'* && $* == *'event=push'* ]] ||
    exit 83
  printf '%s\n' "$EXPECTED_SHA" >> "$API_LOG"
  case ${CURL_MODE:-normal} in
    fail) exit 22;;
    race) "$realgit" -C "$UPSTREAM" push -q origin HEAD:main;;
  esac
  cat "$API_RESPONSE"
else
  [[ $(cat "$DEPLOY_BIN") != unhealthy ]] && echo ok
fi
MOCK
cat > "$scratch/bin/mock-go" <<'MOCK'
#!/usr/bin/env bash
set -eu
case "$1" in
  test) [[ -f version ]];;
  build)
    while (($#)); do
      if [[ $1 == -o ]]; then cp version "$2"; exit; fi
      shift
    done
    exit 82;;
  *) exit 81;;
esac
MOCK
cat > "$scratch/bin/systemctl" <<'MOCK'
#!/usr/bin/env bash
set -eu
case "$1" in
  show) echo loaded;;
  is-active) exit 0;;
  restart) printf '%s\n' "$(cat "$DEPLOY_BIN")" >> "$DEPLOY_LOG";;
  *) exit 80;;
esac
MOCK
cat > "$scratch/bin/sudo" <<'MOCK'
#!/usr/bin/env bash
[[ ${1:-} != -v ]] || exit 0
exec "$@"
MOCK
cat > "$scratch/bin/sleep" <<'MOCK'
#!/usr/bin/env bash
exit 0
MOCK
chmod +x "$scratch/bin/"*

publish() {
  printf '%s\n' "$1" > "$scratch/upstream/version"
  git -C "$scratch/upstream" commit -qam "$1"
  export EXPECTED_SHA
  EXPECTED_SHA=$(git -C "$scratch/upstream" rev-parse HEAD)
  if [[ ${2:-} != no-push ]]; then git -C "$scratch/upstream" push -q origin main; fi
}
response() {
  jq -n --arg sha "${4:-$EXPECTED_SHA}" --arg branch "${5:-main}" --arg event "${6:-push}" \
    --arg status "$1" --arg result "$2" --argjson number "$3" '
    {workflow_runs:[{head_sha:$sha,head_branch:$branch,event:$event,
    status:$status,conclusion:$result,run_number:$number,run_attempt:1,
    head_repository:{full_name:"leoleovich/crossing-watch"}}]}' > "$API_RESPONSE"
}
run() { "$scratch/runner/auto-deploy" "$scratch/live" > "$scratch/auto.log" 2>&1; }
no_restart() { [[ $(wc -l < "$DEPLOY_LOG") == "$1" ]]; }
must_fail() { if run; then echo 'Unexpected successful run'; cat "$scratch/auto.log"; exit 1; fi; }

publish release-2
approved=$EXPECTED_SHA
response in_progress '' 1
run
no_restart 0
response completed failure 1
run
no_restart 0
response completed success 1 0000000000000000000000000000000000000001
run
no_restart 0
response completed success 1 "$approved" main pull_request
run
no_restart 0
printf 'not valid json\n' > "$API_RESPONSE"
must_fail
no_restart 0
export CURL_MODE=fail
must_fail
unset CURL_MODE
no_restart 0
response completed success 1
jq '.workflow_runs += [(.workflow_runs[0] | .run_number=2 | .conclusion="failure")]' "$API_RESPONSE" > "$scratch/ci-stale.json"
mv "$scratch/ci-stale.json" "$API_RESPONSE"
run
no_restart 0
response completed success 3
run
[[ $(cat "$DEPLOY_BIN") == release-2 && $(cat "$DEPLOY_BIN.rev") == "$approved" ]]
no_restart 1
lookups=$(wc -l < "$API_LOG")
run
[[ $(wc -l < "$API_LOG") == "$lookups" ]]
no_restart 1

publish release-3
old_tip=$EXPECTED_SHA
publish release-4 no-push
export EXPECTED_SHA=$old_tip CURL_MODE=race
response completed success 4
must_fail
grep -q 'Remote main moved' "$scratch/auto.log"
unset CURL_MODE
[[ $(cat "$DEPLOY_BIN") == release-2 ]]
no_restart 1

publish unhealthy
response completed success 5
must_fail
grep -q 'Previous version restored and healthy' "$scratch/auto.log"
[[ $(cat "$DEPLOY_BIN") == release-2 && $(cat "$DEPLOY_BIN.rev") == "$approved" ]]
[[ $(cat "$DEPLOY_AUTO_FAILED_FILE") == "$EXPECTED_SHA" ]]
no_restart 3
run
grep -q 'Skipping .* after its earlier deployment failure' "$scratch/auto.log"
no_restart 3

# A new approved SHA can still produce the already installed binary.
publish release-2
response completed success 6
run
grep -q 'App binary unchanged .*no restart' "$scratch/auto.log"
[[ $(cat "$DEPLOY_BIN.rev") == "$EXPECTED_SHA" ]]
no_restart 3

"$src/install-auto-deploy" --help | grep -q 'sudo ./install-auto-deploy'
printf '%s\n' 'Auto-deploy tests passed: exact main push CI, fail-closed, pinned race, unchanged binary, deduplication and rollback.'
