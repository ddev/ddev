#!/usr/bin/env bash

set -euo pipefail

die() { echo "release: $*" >&2; exit 1; }

valid_tag() {
  [[ "$1" =~ ^v1\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z]+([.-][0-9A-Za-z]+)*)?$ ]]
}

prepare() {
  valid_tag "$RELEASE_TAG" || die "invalid release tag $RELEASE_TAG"
  if [[ "$GH_REPO" == ddev/ddev ]]; then
    [[ "$GITHUB_REF" == refs/heads/main ]] || die "production releases must run from main"
    [[ "$RELEASE_TAG" =~ ^v1\.[0-9]+\.[0-9]+(-(alpha|beta|rc)[0-9]*(\.[0-9]+)*)?$ ]] ||
      die "production prereleases must use alpha, beta, or rc"
  fi
  [[ "$NOTES_ISSUE" =~ ^[1-9][0-9]*$ ]] || die "notes_issue must be an issue number"
  [[ -z "$NOTES_COMMENT" || "$NOTES_COMMENT" =~ ^[1-9][0-9]*$ ]] ||
    die "notes_comment must be a comment ID"

  local tag_branches image_tag
  tag_branches="$(sed -nE 's/^var [[:alnum:]_]+TagBranch = "([^"]*)".*/\1/p' pkg/versionconstants/versionconstants.go)"
  [[ -n "$tag_branches" ]] || die "no *TagBranch values found"
  while IFS= read -r image_tag; do
    [[ "$image_tag" == "$RELEASE_TAG" ]] ||
      die "every *TagBranch must name $RELEASE_TAG; run make release-prep TAG=$RELEASE_TAG first"
  done <<<"$tag_branches"

  local candidates count
  candidates="$( {
    gh api "repos/${GH_REPO}/issues/${NOTES_ISSUE}" --jq '{id: "issue", body: (.body // "")}'
    gh api --paginate "repos/${GH_REPO}/issues/${NOTES_ISSUE}/comments" --jq '.[] | {id: (.id | tostring), body: (.body // "")}'
  } | jq -s --arg id "$NOTES_COMMENT" '
    [.[] | select($id == "" or .id == $id) | .body |= gsub("\r"; "")
      | select(.body | test("(^|\n)## Installation\n"))]')"
  count="$(jq length <<<"$candidates")"
  [[ "$count" == 1 ]] || die "found $count notes candidates in issue $NOTES_ISSUE; provide notes_comment if several match"
  jq -r '.[0].body' <<<"$candidates" |
    sed -n '/^## Installation$/,$p' |
    sed -E 's/@ ([A-Za-z0-9][A-Za-z0-9-]*)/@\1/g' > "$RELEASE_NOTES"
  if [[ "$RELEASE_TAG" != *-* ]]; then
    sed -i 's#docs\.ddev\.com/en/latest/#docs.ddev.com/en/stable/#g' "$RELEASE_NOTES"
  fi

  if [[ -z "$PREVIOUS_TAG" ]]; then
    local prerelease=false
    [[ "$RELEASE_TAG" != *-* ]] || prerelease=true
    PREVIOUS_TAG="$(gh api --paginate "repos/${GH_REPO}/releases?per_page=100" |
      jq -sr --arg tag "$RELEASE_TAG" --argjson pre "$prerelease" '
        add | map(select(.tag_name != $tag and (.draft | not) and ($pre or (.prerelease | not))))
        | first | .tag_name // empty')"
  fi
  valid_tag "$PREVIOUS_TAG" || die "provide a published previous_tag"
  [[ "$PREVIOUS_TAG" != "$RELEASE_TAG" ]] || die "previous_tag must differ from release_tag"

  local previous
  previous="$(gh api "repos/${GH_REPO}/releases/tags/${PREVIOUS_TAG}" --jq .draft)"
  [[ "$previous" == false ]] || die "$PREVIOUS_TAG must be a published release"

  # GitHub can generate notes before the remote tag exists when given the commit.
  {
    printf '\n'
    gh api "repos/${GH_REPO}/releases/generate-notes" -f tag_name="$RELEASE_TAG" \
      -f target_commitish="$GITHUB_SHA" -f previous_tag_name="$PREVIOUS_TAG" --jq .body
    cat <<'EOF'

---
💙 DDEV is free and open source, maintained by the nonprofit DDEV Foundation.
If this release saves you time, consider [sponsoring DDEV](https://ddev.com/sponsor).
EOF
  } >> "$RELEASE_NOTES"
  printf 'previous_tag=%s\n' "$PREVIOUS_TAG" >> "$GITHUB_OUTPUT"
}

check_images() {
  valid_tag "$RELEASE_TAG" || die "invalid release tag $RELEASE_TAG"
  # shellcheck source=containers/image-configs.sh
  source containers/image-configs.sh

  local entry repo_suffix extra_repo_suffixes suffix status
  local missing=0
  for entry in "${DDEV_IMAGE_CONFIGS[@]}"; do
    IFS='|' read -r repo_suffix _ _ _ _ _ _ _ extra_repo_suffixes <<<"$entry"
    for suffix in "$repo_suffix" $extra_repo_suffixes; do
      if containers/registry-tag-exists.sh "${DOCKER_ORG}/${suffix}" "$RELEASE_TAG"; then
        continue
      else
        status=$?
      fi
      [[ "$status" == 1 ]] || die "could not verify ${DOCKER_ORG}/${suffix}:${RELEASE_TAG}"
      echo "release: missing image ${DOCKER_ORG}/${suffix}:${RELEASE_TAG}" >&2
      missing=1
    done
  done
  [[ "$missing" == 0 ]] || die "wait for the Image build workflow to publish $RELEASE_TAG, then dispatch the release again"
  echo "release: all ${DOCKER_ORG} images for $RELEASE_TAG are present"
}

create_tag() {
  valid_tag "$RELEASE_TAG" || die "invalid release tag $RELEASE_TAG"
  local matches
  # GoReleaser looks up drafts by title. Check for both title and tag collisions.
  matches="$(gh api --paginate "repos/${GH_REPO}/releases?per_page=100" |
    jq -sc --arg tag "$RELEASE_TAG"       'add | map(select(.tag_name == $tag or (.draft and .name == $tag)))')"
  jq -e --arg tag "$RELEASE_TAG" --arg sha "$GITHUB_SHA" '
    length == 0 or (length == 1 and
      (.[0] | .draft and .tag_name == $tag and .name == $tag and .target_commitish == $sha))
  ' <<<"$matches" >/dev/null || die "an existing release or draft conflicts with $RELEASE_TAG"

  local response tag_sha
  if response="$(gh api "repos/${GH_REPO}/git/ref/tags/${RELEASE_TAG}" 2>&1)"; then
    tag_sha="$(gh api "repos/${GH_REPO}/commits/${RELEASE_TAG}" --jq .sha)"
    [[ "$tag_sha" == "$GITHUB_SHA" ]] || die "$RELEASE_TAG points to $tag_sha, expected $GITHUB_SHA"
  elif [[ "$response" == *'(HTTP 404)'* ]]; then
    gh api "repos/${GH_REPO}/git/refs" -f ref="refs/tags/${RELEASE_TAG}" -f sha="$GITHUB_SHA" >/dev/null
  else
    die "$response"
  fi
}

case "${1:-}" in
  prepare) prepare ;;
  check-images) check_images ;;
  create-tag) create_tag ;;
  *) die "expected prepare, check-images, or create-tag" ;;
esac
