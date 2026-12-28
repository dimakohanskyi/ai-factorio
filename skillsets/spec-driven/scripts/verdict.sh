#!/bin/sh
# Review flow, dry run (D46): comment on the PR if the factory would approve it. It never approves.
# Args: github pr sha change_dir repo. pr 0 = a commit range. Exit 0 = would approve, else not.
set -eu
gh_repo=$1 pr=$2 sha=$3 d=$4 repo=$5
max_lines=800
reasons=
no() { reasons="$reasons- $1
"; }
last() {
	f=$(ls -t "$d/results/$1--$repo"-r*.json 2>/dev/null | head -1)
	if [ -n "$f" ]; then jq -r .verdict "$f"; else echo missing; fi
}

v=$(last ci); [ "$v" = pass ] || no "build, lint or test: $v"
v=$(last qa); [ "$v" = pass ] || no "QA: $v"

# A `Range:` review has no PR: nothing to comment on. The answer is in this log and the QA report.
if [ "$pr" = 0 ]; then
	printf 'reviewed %s\nQA report: reviews/qa--%s.md\n' "$sha" "$repo"
	if [ -z "$reasons" ]; then echo "ready to release"; else printf 'not ready to release:\n%s' "$reasons"; fi
	[ -z "$reasons" ]
	exit
fi

info=$(gh pr view "$pr" --repo "$gh_repo" --json headRefOid,isCrossRepository,author,additions,deletions,state)
me=$(gh api user -q .login)
files=$(gh api "repos/$gh_repo/pulls/$pr/files" --paginate -q '.[] | .filename, .previous_filename // empty')
field() { printf '%s' "$info" | jq -r "$1"; }

v=$(field .state); [ "$v" = OPEN ] || no "the PR is $v"
[ "$(field .headRefOid)" = "$sha" ] || no "new commits after the review started"
[ "$(field .isCrossRepository)" = false ] || no "the PR comes from a fork"
[ "$(field .author.login)" != "$me" ] || no "you are the author: GitHub does not allow self-approval"
n=$(field '.additions + .deletions')
[ "$n" -le "$max_lines" ] || no "large diff: $n changed lines, limit $max_lines"
risky=$(printf '%s\n' "$files" | grep -iE '(^|/)(\.github|migrations?|auth|infra|terraform|deploy)(/|$)|(^|/)auth[^/]*$|\.(sql|tf)$' | head -5 | tr '\n' ' ' || true)
[ -z "$risky" ] || no "risky paths, a person must approve: $risky"
if ! out=$(gh pr checks "$pr" --repo "$gh_repo" --required 2>&1); then
	case $out in *"no required checks"*) ;; *) no "required GitHub checks are not green" ;; esac
fi

body=$(mktemp)
{
	printf '<!-- ai-factorio-review -->\n'
	if [ -z "$reasons" ]; then printf '✅ **ai-factorio review (dry run): would approve** `%.7s`\n' "$sha"
	else printf '⚠️ **ai-factorio review (dry run): would not approve** `%.7s`\n\n%s' "$sha" "$reasons"; fi
	report="$d/reviews/qa--$repo.md"
	if [ -f "$report" ]; then
		printf '\n<details><summary>QA report</summary>\n\n'
		head -c 60000 "$report"
		printf '\n</details>\n'
	fi
} >"$body"

id=$(gh api "repos/$gh_repo/issues/$pr/comments" --paginate -q ".[] | select(.user.login == \"$me\" and ((.body | startswith(\"<!-- ai-factorio-review -->\")) or (.body | startswith(\"<!-- dwizard-review -->\")))) | .id" | head -1)
if [ -n "$id" ]; then gh api -X PATCH "repos/$gh_repo/issues/comments/$id" -F "body=@$body" >/dev/null
else gh pr comment "$pr" --repo "$gh_repo" --body-file "$body"; fi

printf '%s' "$reasons"
[ -z "$reasons" ]
