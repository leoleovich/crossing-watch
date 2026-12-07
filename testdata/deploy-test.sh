#!/usr/bin/env bash
set -euo pipefail

source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
git init -q --bare --initial-branch=main "$scratch/origin.git"
git clone -q "$scratch/origin.git" "$scratch/upstream" 2>/dev/null
git -C "$scratch/upstream" config user.name 'Deploy test'
git -C "$scratch/upstream" config user.email 'deploy-test@example.invalid'
cp "$source_dir/deploy" "$scratch/upstream/deploy"
chmod +x "$scratch/upstream/deploy"
printf 'release-1\n' > "$scratch/upstream/version"
git -C "$scratch/upstream" add deploy version
git -C "$scratch/upstream" commit -qm initial
git -C "$scratch/upstream" push -q origin main
git clone -q --branch main --single-branch "$scratch/origin.git" "$scratch/live"
mkdir "$scratch/bin" "$scratch/install"
export DEPLOY_BIN="$scratch/install/crossing-watch" DEPLOY_LOG="$scratch/systemctl.log"
export PATH="$scratch/bin:$PATH" GO_BIN=mock-go
printf 'old\n' > "$DEPLOY_BIN"

cat > "$scratch/bin/mock-go" <<'MOCK'
#!/usr/bin/env bash
set -eu
case "$1" in
  test)
    [[ ! -e untracked.go ]] || exit 92
    [[ $(cat version) != broken-build ]]
    ;;
  build)
    while (($#)); do
      if [[ $1 == -o ]]; then cp version "$2"; exit; fi
      shift
    done
    exit 91
    ;;
  *) exit 90 ;;
esac
MOCK
cat > "$scratch/bin/systemctl" <<'MOCK'
#!/usr/bin/env bash
set -eu
case "$1" in
  show) echo loaded ;;
  is-active) exit 0 ;;
  restart) printf '%s %s\n' "$2" "$(cat "$DEPLOY_BIN")" >> "$DEPLOY_LOG" ;;
  *) exit 90 ;;
esac
MOCK
cat > "$scratch/bin/curl" <<'MOCK'
#!/usr/bin/env bash
[[ $(cat "$DEPLOY_BIN") != broken-health ]] && echo ok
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

release() {
  printf '%s\n' "$1" > "$scratch/upstream/version"
  git -C "$scratch/upstream" commit -qam "$1"
  git -C "$scratch/upstream" push -q origin main
}
run() { "$scratch/live/deploy" > "$scratch/deploy.log" 2>&1; }
assert_content() { [[ $(cat "$1") == "$2" ]]; }

release release-2
touch "$scratch/live/untracked.go"
run || { cat "$scratch/deploy.log"; exit 1; }
assert_content "$DEPLOY_BIN" release-2
assert_content "$DEPLOY_BIN.prev" old
grep -q 'crossing-watch.service release-2' "$DEPLOY_LOG"

run
grep -q 'Already deployed .*no restart' "$scratch/deploy.log"
! grep -q 'Testing and building' "$scratch/deploy.log"
[[ $(wc -l < "$DEPLOY_LOG") == 1 ]]

# A repository-only change must not restart an identical executable; update the
# marker so later calls can skip the build as well.
echo docs > "$scratch/upstream/notes"
git -C "$scratch/upstream" add notes
git -C "$scratch/upstream" commit -qm documentation
git -C "$scratch/upstream" push -q origin main
run
grep -q 'App binary unchanged .*no restart' "$scratch/deploy.log"
assert_content "$DEPLOY_BIN.rev" "$(git -C "$scratch/upstream" rev-parse HEAD)"
assert_content "$DEPLOY_BIN.prev" old
[[ $(wc -l < "$DEPLOY_LOG") == 1 ]]
run
grep -q 'Already deployed .*no restart' "$scratch/deploy.log"

release broken-build
! run
assert_content "$DEPLOY_BIN" release-2
[[ $(wc -l < "$DEPLOY_LOG") == 1 ]]

release broken-health
! run
assert_content "$DEPLOY_BIN" release-2
assert_content "$DEPLOY_BIN.prev" release-2
grep -q 'Previous version restored and healthy' "$scratch/deploy.log"
[[ $(wc -l < "$DEPLOY_LOG") == 3 ]]

printf 'local change\n' > "$scratch/live/version"
! run
grep -q 'Tracked files have local changes' "$scratch/deploy.log"
git -C "$scratch/live" restore version
git -C "$scratch/live" -c user.name=Test -c user.email=test@example.invalid commit -q --allow-empty -m unpublished
! run
grep -q 'unpublished commits' "$scratch/deploy.log"
[[ $(wc -l < "$DEPLOY_LOG") == 3 ]]
printf '%s\n' 'Deploy tests passed: fast-forward, unchanged commit and binary, tracked-source build, failure rollback, dirty and unpublished changes.'
