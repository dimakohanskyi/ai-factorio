#!/bin/sh
# Wait for the GitHub checks of a PR (D53). Args: github pr. It only reads GitHub. Runs in the clone of the PR branch.
# Exit 0 = go on. Exit 1 = the builder must fix something: the reason is the output.
# Exit 75 = no result (time limit, GitHub error, cancelled check): a person looks, the builder is not started.
set -eu
gh_repo=$1 pr=$2
poll=${GH_CHECKS_POLL:-15} appear=${GH_CHECKS_APPEAR:-120} limit=${GH_CHECKS_LIMIT:-1800} # seconds
start=$(date +%s)
elapsed() { echo $(($(date +%s) - start)); }
stop() { echo "$1. Look at the PR, then \`factory resume\`." >&2; exit 75; }
[ "${pr:-0}" != 0 ] || stop "no PR number"
err=$(mktemp)

# Policy checks (Jira ticket in the PR, approvals) need a person: code cannot fix them, so they do not count here.
code='[.[] | select(((.name + " " + (.workflow // "")) | test("policy"; "i")) | not)]'
# The failure in the log of a job. Its last lines are often only the cleanup of the containers.
failed_lines() {
	log=$(mktemp)
	gh run view --job "$1" --repo "$gh_repo" --log-failed </dev/null 2>&1 | sed 's/^.*[0-9]T[0-9:.]*Z //' >"$log" || true
	hits=$(grep -nE -B 3 -A 6 -e '--- FAIL|^FAIL|##\[error\]|panic:|^E  |[Ee]rror: ' "$log" | sed 's/^[0-9]*[-:]//' | tail -n 55 || true)
	if [ -n "$hits" ]; then printf '%s\n' "$hits"; else tail -n 55 "$log"; fi
	rm -f "$log"
}

errors=0 settled=0
while :; do
	ok=yes
	info=$(gh pr view "$pr" --repo "$gh_repo" --json mergeable,headRefOid,baseRefName 2>"$err") || ok=no
	if [ $ok = yes ]; then
		checks=$(gh pr checks "$pr" --repo "$gh_repo" --json name,bucket,link,workflow 2>"$err") || {
			if grep -q "no checks reported" "$err"; then checks='[]'
			elif ! printf '%s' "$checks" | jq -e 'type == "array"' >/dev/null 2>&1; then ok=no; fi
		}
	fi
	if [ $ok = no ]; then
		errors=$((errors + 1))
		[ $errors -lt 5 ] || stop "GitHub error: $(cat "$err")"
		sleep "$poll"; continue
	fi
	errors=0
	field() { printf '%s' "$info" | jq -r "$1"; }
	n() { printf '%s' "$checks" | jq "$code | map(select($1)) | length"; }

	if [ "$(field .mergeable)" = CONFLICTING ]; then
		base=$(field .baseRefName)
		echo "The PR has a merge conflict with $base, so GitHub does not run its CI. Run \`git fetch origin $base && git merge origin/$base\`, resolve the conflicts, run the checks, and push."
		exit 1
	fi

	# Is GitHub's head our commit? It can lag after a push, and a green check of the old commit proves nothing.
	head=$(field .headRefOid) mine=$(git rev-parse HEAD)
	pushed=yes
	if [ "$head" != "$mine" ]; then
		git fetch -q origin "$head" 2>/dev/null || true
		git merge-base --is-ancestor "$mine" "$head" 2>/dev/null || pushed=no # an ancestor: someone added commits to the PR
	fi
	if [ $pushed = no ] && [ "$(elapsed)" -ge "$appear" ]; then
		echo "The PR head is $head, but the work is at $mine. Push the branch: \`git push origin HEAD\`."
		exit 1
	fi

	if [ $pushed = yes ]; then
		if [ "$(n '.bucket == "pending"')" -gt 0 ]; then settled=0
		elif [ "$(n '.bucket != "skipping"')" -gt 0 ]; then
			settled=$((settled + 1))
			[ $settled -lt 2 ] || break # twice: a second workflow can start a moment after the first
		elif [ "$(elapsed)" -ge "$appear" ]; then break; fi
	fi
	[ "$(elapsed)" -lt "$limit" ] || stop "the GitHub checks did not finish in $((limit / 60)) minutes"
	sleep "$poll"
done

printf '%s' "$checks" | jq -r '.[] | "\(.bucket)\t\(.name)"'
policy=$(printf '%s' "$checks" | jq -r ".[] | select(.bucket == \"fail\") | .name | select(test(\"policy\"; \"i\"))")
[ -z "$policy" ] || printf 'note: a policy check is red, a person must fix it: %s\n' "$policy"
[ "$(n '.bucket != "skipping"')" -gt 0 ] || echo "note: this PR has no GitHub checks for the code"

if [ "$(n '.bucket == "fail"')" -gt 0 ]; then
	printf '%s' "$checks" | jq -r "$code | .[] | select(.bucket == \"fail\") | \"\(.link)\t\(.name)\"" | head -n 3 | while IFS="$(printf '\t')" read -r link name; do
		printf '\nRED on GitHub: %s (%s)\n' "$name" "$link"
		job=$(printf '%s' "$link" | sed -n 's|.*/job/\([0-9][0-9]*\).*|\1|p')
		[ -z "$job" ] || failed_lines "$job"
	done
	exit 1
fi
[ "$(n '.bucket == "cancel"')" = 0 ] || stop "a GitHub check was cancelled"
echo "GitHub checks: ok"
