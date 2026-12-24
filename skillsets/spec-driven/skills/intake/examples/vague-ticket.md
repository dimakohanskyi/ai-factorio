# Example: a vague ticket gives `unclear`

## ticket.md

```
# Make health better
The health endpoint should show more info. Also it is slow sometimes.
```

## intake.md

```
# Intake: make-health-better
Verdict: unclear

## Summary
Add more data to the health endpoint and make it faster.

## Acceptance criteria
None.

## Scope
- Repos: dwizard-mock
- Areas: the /health handler
- Non-goals: None stated.

## Gaps
- Acceptance criteria: the ticket has none. "More info" is not testable. Cite: ticket line 2.
- Goal: "slow sometimes" gives no load, no time, and no target. Cite: ticket line 2.
- Consistency: two separate goals in one ticket. Cite: ticket line 2.

## Questions
1. Which fields must /health return (for example version, uptime)?
2. What response time is the target, and under which load?
3. Is the speed fix part of this change, or a separate ticket?
```

## result file

```json
{
  "step": "intake",
  "round": 1,
  "verdict": "unclear",
  "summary": "No acceptance criteria; 3 questions.",
  "feedback": "1. Which fields must /health return (for example version, uptime)?\n2. What response time is the target, and under which load?\n3. Is the speed fix part of this change, or a separate ticket?"
}
```
