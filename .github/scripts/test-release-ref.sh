#!/usr/bin/env bash

# Checks the release workflow: its tag form, the attestation subjects and
# bundle, the install instructions it writes, the tag checkout, and the
# publish step. Steps run here with stubs in place of GitHub.

set -euo pipefail

repo_root=$(git rev-parse --show-toplevel)
workflow="$repo_root/.github/workflows/release.yml"
helper="$repo_root/.github/scripts/checkout-release-ref.sh"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# Quoted here-documents keep workflow expressions and shell variables literal.
require_fragments() {
  local fragment
  while IFS= read -r fragment; do
    if ! grep -Fq -- "$fragment" "$1"; then
      printf 'Missing in %s: %s\n' "$1" "$fragment" >&2
      exit 1
    fi
  done
}

require_fragments "$workflow" <<'EXPECTED'
bash .github/scripts/checkout-release-ref.sh "$RELEASE_REF" refs/remotes/origin/main
GH_REPO: ${{ github.repository }}
EXPECTED

# The tag is the only version source: vMAJOR.MINOR.PATCH with an optional
# -PRERELEASE suffix.
version_re=$(sed -nE "s/^[[:space:]]*version_re='([^']*)'\$/\\1/p" "$workflow")
if [ -z "$version_re" ]; then
  echo 'release workflow must check tags with version_re' >&2
  exit 1
fi
# just release and the Changelog workflow check tags with the same pattern.
for other in "$repo_root/justfile" "$repo_root/.github/workflows/changelog.yml"; do
  other_re=$(sed -nE "s/^[[:space:]]*version_re='([^']*)'\$/\\1/p" "$other")
  if [ "$other_re" != "$version_re" ]; then
    echo "${other#"$repo_root"/} must check tags with the release workflow's version_re" >&2
    exit 1
  fi
done
# git-cliff must treat the same tags as releases. TOML doubles backslashes.
cliff_re=$(sed -nE 's/^tag_pattern = "(.*)"$/\1/p' "$repo_root/cliff.toml" | sed 's/\\\\/\\/g')
if [ "$cliff_re" != "$version_re" ]; then
  echo "cliff.toml tag_pattern must match the release workflow's version_re" >&2
  exit 1
fi
# A tag push on a commit whose message skips CI starts no workflow, and a
# later release can tag the changelog commit.
if grep -Fq '[skip ci]' "$repo_root/justfile" "$repo_root/.github/workflows/changelog.yml"; then
  echo 'changelog commits must not skip CI' >&2
  exit 1
fi
require_fragments "$repo_root/.github/workflows/changelog.yml" <<'EXPECTED'
bash .github/scripts/checkout-release-ref.sh "$EVENT_REF" refs/remotes/origin/main
EXPECTED
require_fragments "$workflow" <<'EXPECTED'
if [[ ! "$tag" =~ $version_re ]]; then
EXPECTED
for good_tag in v0.1.0 v1.2.3 v10.20.30 v1.2.3-rc.1 v1.2.3-alpha-2 v0.1.0-dryrun; do
  if [[ ! "$good_tag" =~ $version_re ]]; then
    echo "version_re must accept $good_tag" >&2
    exit 1
  fi
done
for bad_tag in 0.1.0 v1 v1.2 v1.2.3.4 v01.2.3 v1.02.3 v1.2.3- v1.2.3-rc..1 v1.2.3+build \
  'v1.2.3-rc/1' 'v1.2.3-rc#1' 'v#probe' 'v%2Fprobe' 'v/path' 'v?probe'; do
  if [[ "$bad_tag" =~ $version_re ]]; then
    echo "version_re must reject $bad_tag" >&2
    exit 1
  fi
done

require_fragments "$workflow" <<'EXPECTED'
name="bxtr_${version}_${goos}_${goarch}"
out="dist/work/${name}/bin/bxtr"
EXPECTED
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do
  if ! grep -Fxq "            $target" "$workflow"; then
    echo "release workflow must build $target" >&2
    exit 1
  fi
done
require_fragments "$workflow" <<'EXPECTED'
cat dist/release/checksums.txt
(cd dist/work && sha256sum -- */bin/bxtr)
grep -Fxq "${archive_digest}  ${smoke_name}.tar.gz"
grep -Fxq "${binary_digest}  ${smoke_name}/bin/bxtr"
subject-checksums: dist/work/attestation-subjects.txt
cp README.md LICENSE "dist/work/${name}/"
test -f "$packaged/LICENSE"
EXPECTED
test -f "$repo_root/LICENSE"
# The version reaches the binary only through -ldflags -X, and the smoke test
# checks that the packaged binary reports it.
require_fragments "$workflow" <<'EXPECTED'
-ldflags "-s -w -X main.version=${version}"
test "$("$binary" --version)" = "bxtr ${version}"
EXPECTED
(cd "$repo_root" && CGO_ENABLED=0 go build -ldflags "-X main.version=1.2.3" -o "$tmp/bxtr" .)
if [ "$("$tmp/bxtr" --version)" != 'bxtr 1.2.3' ]; then
  echo 'release build flags must inject the tag version into the binary' >&2
  exit 1
fi
require_fragments "$workflow" <<'EXPECTED'
cp "$BUNDLE_PATH" "dist/release/bxtr_${VERSION}.sigstore.json"
EXPECTED
if grep -Eq '^[[:space:]]*cache: true' "$workflow"; then
  echo 'release jobs must not restore a tool cache' >&2
  exit 1
fi
# The release notes carry the git-cliff changelog for the tag, so GitHub's
# generated notes would list the pull requests twice.
require_fragments "$workflow" <<'EXPECTED'
git-cliff --current --strip header --output dist/work/CHANGELOG.md
if ! grep -Fq "## ${TAG} " dist/work/CHANGELOG.md; then
EXPECTED
if grep -Fq -- '--generate-notes' "$workflow"; then
  echo "Generated release notes would duplicate the changelog" >&2
  exit 1
fi

# Run the workflow's notes step, then run the install commands it prints the
# way a pasted block runs: without set -e, with stubs for the real commands.
# extract_step NAME prints the run script of the workflow step NAME.
extract_step() {
  awk -v name="- name: $1" '
    !step && index($0, name) { step = 1; next }
    step && /run: \|/ { script = 1; next }
    script && (/^      - name:/ || /^  [a-z][a-z-]*:$/) { exit }
    script { sub(/^          /, ""); print }
  ' "$workflow"
}
for step in 'Resolve release ref' 'Verify and check out requested tag commit' \
  'Generate changelog' 'Generate release notes' 'Publish GitHub release'; do
  if [ -z "$(extract_step "$step")" ]; then
    echo "release workflow must have the step: $step" >&2
    exit 1
  fi
done
extract_step 'Generate release notes' >"$tmp/generate-notes.sh"
install_stubs="$tmp/install-stubs"
install_log="$tmp/install.log"
mkdir -p "$install_stubs"
cat >"$install_stubs/gh" <<'STUB'
#!/usr/bin/env bash
name=${0##*/}
echo "$name $*" >>"$RELEASE_TEST_LOG"
case "$name $*" in "${RELEASE_TEST_FAIL:-none}"*) exit 1 ;; esac
STUB
chmod +x "$install_stubs/gh"
for stub in shasum tar mkdir install; do
  cp "$install_stubs/gh" "$install_stubs/$stub"
done

# render_install_block ATTESTED writes the notes and extracts their first
# bash block, the install commands.
render_install_block() {
  rm -rf "$tmp/notes"
  mkdir -p "$tmp/notes/dist/release" "$tmp/notes/dist/work"
  printf '%s\n' '## v1.2.3 (2026-01-02)' '' '### Features' '' '- feat: a change' \
    >"$tmp/notes/dist/work/CHANGELOG.md"
  (
    cd "$tmp/notes"
    TAG=v1.2.3 VERSION=1.2.3 COMMIT=abc123 GITHUB_REPOSITORY=owner/repo ATTESTED=$1 \
      bash "$tmp/generate-notes.sh"
  )
  awk -f - "$tmp/notes/dist/release/RELEASE_NOTES.md" >"$tmp/install-block.sh" <<'AWK'
    /^```bash$/ && !seen { block = 1; seen = 1; next }
    block && /^```$/ { exit }
    block
AWK
}

# run_install_block [COMMAND] runs the block; a stub whose command line starts
# with COMMAND fails.
run_install_block() {
  : >"$install_log"
  HOME="$tmp/home" PATH="$install_stubs:$PATH" RELEASE_TEST_LOG="$install_log" \
    RELEASE_TEST_FAIL=${1:-} bash "$tmp/install-block.sh"
}

render_install_block true
notes="$tmp/notes/dist/release/RELEASE_NOTES.md"
# The changelog must follow the install block, which the checks below take
# from the first bash block in the notes.
install_end=$(awk '/^```$/ { print NR; exit }' "$notes")
changelog_start=$(awk '$0 == "## v1.2.3 (2026-01-02)" { print NR; exit }' "$notes")
if ! grep -Fxq -- '- feat: a change' "$notes" ||
  [ -z "$install_end" ] || [ -z "$changelog_start" ] ||
  [ "$changelog_start" -le "$install_end" ]; then
  echo 'release notes must include the changelog after the install instructions' >&2
  exit 1
fi
if run_install_block 'gh attestation verify' ||
  ! grep -Fxq 'gh attestation verify bxtr_1.2.3_darwin_arm64.tar.gz --repo owner/repo --signer-workflow owner/repo/.github/workflows/release.yml --source-ref refs/tags/v1.2.3' "$install_log" ||
  grep -Eq '^(tar|mkdir|install) ' "$install_log"; then
  echo 'generated install instructions must not extract an archive that fails provenance verification' >&2
  exit 1
fi
if run_install_block shasum || grep -Eq '^(gh attestation|tar|mkdir|install) ' "$install_log"; then
  echo 'generated install instructions must stop at a failed checksum' >&2
  exit 1
fi
if ! run_install_block ||
  ! grep -Fxq 'gh release download v1.2.3 --repo owner/repo --pattern bxtr_1.2.3_darwin_arm64.tar.gz --pattern checksums.txt' "$install_log" ||
  ! grep -Fxq 'tar -xzf bxtr_1.2.3_darwin_arm64.tar.gz' "$install_log" ||
  ! grep -Fxq "install -m 755 bxtr_1.2.3_darwin_arm64/bin/bxtr $tmp/home/.local/bin/bxtr" "$install_log"; then
  echo 'generated install instructions must download the release tag and install its binary' >&2
  exit 1
fi
render_install_block false
if ! run_install_block ||
  grep -Fq 'gh attestation' "$install_log" ||
  ! grep -q '^install ' "$install_log"; then
  echo 'a release without attestations must install without a provenance check' >&2
  exit 1
fi

# The run must start on a tag ref: the provenance names the ref it started on.
extract_step 'Resolve release ref' >"$tmp/resolve-ref.sh"
resolve_ref() {
  : >"$tmp/resolve-output"
  (cd "$tmp" && EVENT_REF=$1 GITHUB_OUTPUT="$tmp/resolve-output" bash "$tmp/resolve-ref.sh")
}
if ! resolve_ref refs/tags/v1.2.3 2>/dev/null ||
  ! grep -Fxq 'tag=v1.2.3' "$tmp/resolve-output" ||
  ! grep -Fxq 'ref=refs/tags/v1.2.3' "$tmp/resolve-output"; then
  echo 'release workflow must resolve a version tag ref' >&2
  exit 1
fi
for bad_ref in refs/heads/main refs/tags/v1.2 refs/pull/1/merge; do
  if resolve_ref "$bad_ref" 2>/dev/null; then
    echo "release workflow must refuse to run on $bad_ref" >&2
    exit 1
  fi
done

# checkout-release-ref.sh must check out the tag, never a same-named branch,
# and only a tag on the base branch.
git -C "$tmp" init -q -b main
git -C "$tmp" config user.email test@example.com
git -C "$tmp" config user.name 'Release workflow test'
git -C "$tmp" config commit.gpgsign false
git -C "$tmp" config tag.gpgsign false

printf 'tag\n' >"$tmp/version"
git -C "$tmp" add version
git -C "$tmp" commit -qm 'tag commit'
tag_commit=$(git -C "$tmp" rev-parse HEAD)
git -C "$tmp" tag -am 'annotated release tag' v1.2.3
git -C "$tmp" tag v1.2.4
printf 'main\n' >"$tmp/version"
git -C "$tmp" commit -qam 'later main commit'
main_commit=$(git -C "$tmp" rev-parse HEAD)
git -C "$tmp" update-ref refs/remotes/origin/main main

git -C "$tmp" switch -qc side "$tag_commit"
printf 'side\n' >"$tmp/version"
git -C "$tmp" commit -qam 'unmerged side commit'
side_commit=$(git -C "$tmp" rev-parse HEAD)
git -C "$tmp" tag v1.3.0

git -C "$tmp" switch -qc v1.2.3 "$tag_commit"
printf 'branch\n' >"$tmp/version"
git -C "$tmp" commit -qam 'same-named branch commit'
branch_commit=$(git -C "$tmp" rev-parse HEAD)

resolved=$(cd "$tmp" && bash "$helper" refs/tags/v1.2.3 main)
head=$(git -C "$tmp" rev-parse HEAD)

if [ "$resolved" != "$tag_commit" ] || [ "$head" != "$tag_commit" ]; then
  echo "expected explicit tag commit $tag_commit, resolved $resolved with HEAD $head" >&2
  exit 1
fi
if [ "$resolved" = "$branch_commit" ]; then
  echo "resolved same-named branch commit $branch_commit instead of tag" >&2
  exit 1
fi

lightweight=$(cd "$tmp" && bash "$helper" refs/tags/v1.2.4 main)
if [ "$lightweight" != "$tag_commit" ]; then
  echo "expected lightweight tag commit $tag_commit, resolved $lightweight" >&2
  exit 1
fi

# expect_helper_error MESSAGE ARGS... runs the helper and checks it fails
# with MESSAGE.
expect_helper_error() {
  local message=$1 output
  shift
  if output=$(cd "$tmp" && bash "$helper" "$@" 2>&1); then
    echo "expected checkout-release-ref.sh $* to fail" >&2
    exit 1
  fi
  case "$output" in
    *"$message"*) ;;
    *) echo "checkout-release-ref.sh $* failed unclearly: $output" >&2; exit 1 ;;
  esac
}

expect_helper_error 'Requested release tag is missing: refs/tags/v9.9.9' refs/tags/v9.9.9 main
for unsafe_tag in 'v#probe' 'v%2Fprobe' 'v/path' 'v?probe'; do
  expect_helper_error "Release tag must match project-safe syntax: $unsafe_tag" "refs/tags/$unsafe_tag" main
done
expect_helper_error 'Release base ref is required' refs/tags/v1.2.3
expect_helper_error 'Release base is missing: refs/remotes/origin/gone' refs/tags/v1.2.3 refs/remotes/origin/gone
expect_helper_error "Release tag v1.3.0 is not on main: $side_commit" refs/tags/v1.3.0 main

# Run the workflow's verify step: the run's commit must be the tag's commit,
# and the tag must be on origin/main.
mkdir -p "$tmp/.github/scripts"
cp "$helper" "$tmp/.github/scripts/"
extract_step 'Verify and check out requested tag commit' >"$tmp/verify-ref.sh"
verify_ref() {
  : >"$tmp/verify-output"
  (
    cd "$tmp"
    RELEASE_REF=$1 EVENT_SHA=$2 GITHUB_OUTPUT="$tmp/verify-output" bash "$tmp/verify-ref.sh"
  )
}
annotated_object=$(git -C "$tmp" rev-parse refs/tags/v1.2.3)
for event_sha in "$tag_commit" "$annotated_object"; do
  if ! verify_ref refs/tags/v1.2.3 "$event_sha" 2>/dev/null ||
    ! grep -Fxq "commit=$tag_commit" "$tmp/verify-output"; then
    echo "verify step must accept a run on the tag's own commit ($event_sha)" >&2
    exit 1
  fi
done
if verify_ref refs/tags/v1.2.3 "$main_commit" 2>/dev/null; then
  echo 'verify step must refuse a run that started on another commit' >&2
  exit 1
fi
if verify_ref refs/tags/v1.3.0 "$side_commit" 2>/dev/null; then
  echo 'verify step must refuse a tag that is not on origin/main' >&2
  exit 1
fi

# Run the workflow's publish step with a stub gh: it creates a missing
# release, and leaves a published release or a draft alone.
if grep -Eq 'gh release (edit|upload)' "$workflow"; then
  echo 'publish must not change an existing release' >&2
  exit 1
fi
extract_step 'Publish GitHub release' >"$tmp/publish.sh"
publish_stubs="$tmp/publish-stubs"
mkdir -p "$publish_stubs"
cat >"$publish_stubs/gh" <<'STUB'
#!/usr/bin/env bash
echo "gh $*" >>"$RELEASE_TEST_LOG"
case "$1 $2" in
  "api "*) printf "commit\t%s\n" "$RELEASE_TEST_COMMIT" ;;
  "release view")
    case $RELEASE_TEST_STATE in
      missing) exit 1 ;;
      draft) echo true ;;
      published) echo false ;;
    esac ;;
esac
STUB
chmod +x "$publish_stubs/gh"
publish_log="$tmp/publish.log"
# run_publish STATE [REMOTE_COMMIT] runs the publish step against a release in STATE.
run_publish() {
  : >"$publish_log"
  rm -rf "$tmp/publish"
  mkdir -p "$tmp/publish"
  (
    cd "$tmp/publish"
    PATH="$publish_stubs:$PATH" RELEASE_TEST_LOG="$publish_log" RELEASE_TEST_STATE=$1 \
      RELEASE_TEST_COMMIT=${2:-abc123} EXPECTED_COMMIT=abc123 TAG=v1.2.3 PRERELEASE=false \
      GITHUB_RUN_ID=1 GITHUB_REPOSITORY=owner/repo bash "$tmp/publish.sh"
  )
}
if run_publish missing def456 2>"$tmp/moved" ||
  ! grep -Fq 'tag moved from abc123 to def456' "$tmp/moved" ||
  grep -q '^gh release create' "$publish_log"; then
  echo 'publish must reject a tag that moved after build verification' >&2
  exit 1
fi
if ! run_publish missing 2>/dev/null || ! grep -q '^gh release create v1.2.3 ' "$publish_log"; then
  echo 'publish must create a release that does not exist yet' >&2
  exit 1
fi
for state in draft published; do
  if run_publish "$state" 2>/dev/null || grep -q '^gh release create' "$publish_log"; then
    echo "publish must fail and leave a $state release unchanged" >&2
    exit 1
  fi
done
