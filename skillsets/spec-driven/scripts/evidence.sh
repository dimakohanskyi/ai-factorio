#!/bin/sh
# The one PR comment of a change (D31, D50): is it ready, what is proven, what is left for a person.
# Args: github pr change_dir repo. A script, not an agent, so it cannot invent results: it copies the QA report.
# It edits its own comment (marker <!-- ai-factorio -->), never `--edit-last`: agents post as the human's account.
set -eu
gh_repo=$1 pr=$2 d=$3 repo=$4
report="$d/reviews/qa--$repo.md"
[ -f "$report" ] || { echo "no QA report: $report" >&2; exit 1; }

# The body of one report section. A header is a line of capitals only.
section() { awk -v h="$1" '/^ *[A-Z][A-Z ]+ *$/ { gsub(/^ +| +$/, ""); on = ($0 == h); next } on && NF { sub(/^ +/, ""); print }' "$report"; }
# At most $2 bullets of a section, without a "None." line.
bullets() { section "$1" | grep '^- ' | grep -vi '^- none\.*$' | head -n "$2" || true; }
# check<TAB>result<TAB>evidence of each table row. The command cell can hold "|", so the result is found by its value.
rows() {
	{ section "HUMAN PROOF"; section PROOF; } | awk -F'|' '/^\|/ {
		for (i = 3; i < NF; i++) {
			r = $i; gsub(/^ +| +$/, "", r)
			if (r == "PASS" || r == "FAIL" || r == "NOT VERIFIED") {
				c = $2; gsub(/^ +| +$/, "", c)
				if (c ~ /^None/) next
				e = $(i + 1); for (j = i + 2; j < NF; j++) e = e "|" $j
				gsub(/^ +| +$/, "", e)
				print c "\t" r "\t" e; next
			}
		}
	}'
}

last=$(ls "$d/results/qa--$repo"-r*.json | awk '{ n = $0; sub(/.*-r/, "", n); sub(/\.json$/, "", n); if (n + 0 > m) { m = n + 0; f = $0 } } END { print f }')
verdict=$(jq -r .verdict "$last")
accepted=$(jq -r '.summary // "" | select(startswith("accepted by human: ")) | sub("accepted by human: "; "")' "$last")
total=$(rows | wc -l | tr -d ' ')
proven=$(rows | awk -F'\t' '$2 == "PASS"' | wc -l | tr -d ' ')

ready=no
if [ -n "$accepted" ] || { [ "$verdict" = pass ] && [ "$total" -gt 0 ] && [ "$proven" = "$total" ]; }; then ready=yes; fi

body=$(mktemp)
{
	printf '<!-- ai-factorio -->\n'
	if [ -n "$accepted" ]; then printf '✅ **Ready to merge** · accepted by the owner: %s · %s of %s checks proven\n' "$accepted" "$proven" "$total"
	elif [ "$ready" = yes ]; then printf '✅ **Ready to merge** · %s of %s checks proven\n' "$proven" "$total"
	else printf '⚠️ **Proof needed** · %s of %s checks proven\n' "$proven" "$total"; fi

	if [ "$ready" = no ]; then
		todo=$(bullets "YOUR CHECKS" 3)
		[ -n "$todo" ] || todo=$(rows | awk -F'\t' '$2 != "PASS" { print "- " $1 }' | head -n 3)
		[ -n "$todo" ] || todo="- See the QA report: $(jq -r .summary "$last")"
		printf '\n**For you to check**\n%s\n' "$todo"
	fi
	res=$(bullets RESULTS 5)
	[ -z "$res" ] || printf '\n**Proven**\n%s\n' "$res"
	if [ "$total" -gt 0 ]; then
		printf '\n<details><summary>All checks</summary>\n\n| Check | Result | Evidence |\n|---|---|---|\n'
		rows | awk -F'\t' '{ print "| " $1 " | " $2 " | " $3 " |" }'
		printf '\n</details>\n'
	fi
} >"$body"

id=$(gh api "repos/$gh_repo/issues/$pr/comments" --paginate --jq '.[] | select(.body | startswith("<!-- ai-factorio -->") or startswith("<!-- dwizard -->")) | .id' | head -n 1)
if [ -n "$id" ]; then gh api -X PATCH "repos/$gh_repo/issues/comments/$id" -F "body=@$body" >/dev/null
else gh pr comment "$pr" --repo "$gh_repo" --body-file "$body"; fi

labels=$(gh pr view "$pr" --repo "$gh_repo" --json labels --jq '.labels[].name')
has() { printf '%s\n' "$labels" | grep -qx "$1"; }
# dwizard:ready is the label of the old product name (D65).
if has dwizard:ready; then gh pr edit "$pr" --repo "$gh_repo" --remove-label dwizard:ready; fi
if [ "$ready" = yes ]; then
	gh label create ai-factorio:ready --color 0E8A16 --description "ai-factorio: every check passed" --force --repo "$gh_repo"
	gh pr edit "$pr" --repo "$gh_repo" --add-label ai-factorio:ready
elif has ai-factorio:ready; then
	gh pr edit "$pr" --repo "$gh_repo" --remove-label ai-factorio:ready # from an earlier round
fi
