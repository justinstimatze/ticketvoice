# Changelog

## Rovo's renamed Jira tools are checked again — 2026-11-10

On 2026-11-02 the claude.ai Atlassian connector renamed its comment tool to
`addOrEditJiraIssueComment` and moved the worklog tool behind `executeWrite`, as
`addOrEditJiraIssueWorklog` with its body in `comment`. Since then Rovo comments and worklogs
reached Jira unchecked. Both are now checked and tagged like the old tools, whose names stay for
servers that haven't renamed. An edit (`commentId` or `worklogId` set) is checked as a new post,
since it replaces the whole body.

An `executeWrite` call whose `name` is a Jira prose operation is checked on its `inputs`, and the
tag is written back inside `inputs` with `name` and `cloudId` kept. Any other `executeWrite`, such
as `createJiraIssueLink`, passes through. The PreToolUse matcher has to name the new tools:

    mcp__.*__(createJiraIssue|editJiraIssue|addCommentToJiraIssue|addOrEditJiraIssueComment|addWorklogToJiraIssue|executeWrite)|Bash

## The freshness checks count a Jira read — 2026-11-05

A `getJiraIssue` on any Atlassian server now counts as a full read for both the `Stop` freshness
check and the branch-ticket nudge, and a `createJiraIssue` result's `key` counts as read. A
`searchJiraIssuesUsingJql` result doesn't, for the same reason a Linear list doesn't. The
branch-ticket nudge also finds a Jira parent, at `fields.parent.key`, and asks for it to be read
too. Jira keys
still have to be named in `TICKETVOICE_FRESH_KEYS` (e.g. `CUR,RE`); the default stays `CUR`.

## A release note gets a check of its own — 2026-11-01

`ticketvoice --check <file> -field release-note [-json]` checks a product release note: a word
budget per entry (story 90, minor line 30), a story body sentence that repeats its summary (at
least three of its content words, and 60% of them, already in the summary), `cope-gate` with the
embedded `release_note.effigy` card, and `basanite`. Run over 58 published notes, the repeat check
raised 19 flags across 193 entries; of six read, five repeated the summary and one added a host
name the summary left out.

## A ticket named in a reply must have been read since the last compaction — 2026-10-06

`ticketvoice stop` also holds a turn whose text names a ticket id with no full read since the
newest compaction boundary in the transcript. A full read is a `get_issue` from linear-strict,
linear-official or linear-full, a `ticket-facts` run naming the id, or a `create_issue` whose
result carries it. A list or search result doesn't count. The block names every stale id and the
one batch command that refreshes them, and a turn already held once is let go, so an id that can't
be read never loops. Keys come from `TICKETVOICE_FRESH_KEYS` (default `CUR`; empty turns it off).
Replayed on jupiter's transcript up to its 2026-10-06 rerank, it names all 26 ids that reply cited,
including the parked CUR-2729 it called red and the three finished tickets it listed as open work.
Only lines after the boundary are decoded: 1.1 s on a 288k-line transcript, down from 7.6 s.

## Merge upstream's auto-rewrite removal into the Jira branch — 2026-10-06

Upstream dropped auto-rewrite and `internal/autorewrite`; this branch had kept it Linear-only and
added `taggedRewrite`, `tryAutoRewrite` and the evidence-token guard around it. All of that goes
with it. `pendingLabel` takes the branch's `body.Kind`, since a Jira call judges several fields.
The two `TestMain`s are folded into upstream's `testmain_test.go`; the closed-port Anthropic
endpoint the branch's copy set is dropped, since nothing makes a model call now.

## A denied write holds the turn until it's rewritten or dropped — 2026-10-06

`ticketvoice stop` is a new `Stop` hook. Auto-rewrite (2026-09-05) existed because an agent
handed a denied ticket back to the operator instead of rewriting it; with the rewriter gone, the
same gap needs closing from the other side. While a session has a denied write that never landed,
the turn can't end: the hook names each write with its reason and a short id. `ticketvoice drop
<id> --reason "<why>"` clears one on purpose. After three blocked turn ends a write is given up on,
and every drop is logged to `dropped.jsonl`. Attempt records now carry the write's label and deny
reason. The block-and-give-up shape follows plancheck's ExitPlanMode gate.

## No model writes prose for the author — 2026-10-06

Auto-rewrite is gone, and `internal/autorewrite` with it. A flagged write is denied with its
reason, and nothing replaces or is offered in place of the author's text. The rewriter saw one
section or comment at a time; of 450 rewrites recorded from 2026-09-24 to 2026-10-06, 112 changed
what the text claimed and 25 now say something false or the opposite (CUR-1957: "doesn't measure
#1838 on its own" became "isolates #1838 from the planner"). Offering the rewrite with the deny,
tried the same night, still leaves an agent free to resend it unread. `ANTHROPIC_API_KEY`,
`TICKETVOICE_REWRITE_MODEL`, `TICKETVOICE_ANTHROPIC_ENDPOINT` and `TICKETVOICE_NO_AUTOREWRITE` are
no longer read.

## gh-write reads `--body-file` itself — 2026-10-01

Every `gh-write` call from Claude Code ran sandboxed. The `gh-write *` sandbox exclusion matches a
bare command, and a `<<` heredoc or `< file` redirect stops it matching — the same as `$(…)` and
pipes. Tested with `gh pr list`: bare works; with `<<'EOF'` or `< /dev/null` the proxy denies
`api.github.com`. gh-write took its body only on stdin, so no call could match.

gh-write now takes `--body-file FILE`, `--body-file=FILE` and `-F FILE` itself instead of refusing
them. It reads the file, runs the same gate, and passes the bytes to `gh` on stdin; `gh` never sees
the path. The hook reads the path out of the command the way it reads `< file`. The flag was
refused only because `gh` would read the file past the gate; that stops being true once gh-write
reads it. `--body`/`-b` stay refused: an inline quoted body is what the hook can't parse. The raw
`gh` deny now suggests `--body-file` rather than `< file`.

## Merge upstream v0.5.5 into the Jira branch — 2026-10-01

Upstream's auto-rewrite and linear-strict were written against one prose field per call; this
branch extracts a list of them, so a Jira create carries a summary and a body. Where the two met:

- Auto-rewrite stays Linear-only, the scope upstream gave it. A Linear call carries one field, so
  it is fed the body field; extending it to Jira is left for later.
- `budgetgate.Evaluate` stays diagnostic-only, with shape advice appended by callers from
  `Advice`. Upstream's `EvaluateWith` keeps its guidance argument for linear-strict's sections and
  appends it only when non-empty, so a whole body is not handed the four-slot template twice.
- The already-tagged test moves to upstream's rune comparison inside `tagField`, so a Jira body
  opening "🤖" on its own line is not tagged a second time.
- The README matcher takes upstream's any-server `mcp__.*__` form with the Jira methods added.

## A raw `gh` write is denied and pointed at gh-write — 2026-09-29

A 318-word `gh pr comment 1568 --body-file <path>` went out with no check on 2026-09-28: the hook
ran on the Bash call, found no `gh-write`, and exited 0. The same text as a Linear comment is
denied at 120 words. A `gh issue|pr create|comment|edit` or `gh pr review` with a body flag, and a
`gh api` call with a `body=` field, are now denied with the `gh-write` command that replaces them.
gh-write gains `pr review` and `comment edit <id>`, so every denied form has a gated equivalent.
The hook fails open when `gh-write` isn't installed.

A `gh-write` call now only counts in command position. Writing this change, a script whose own
heredoc quoted a `gh-write issue create ... <<'EOF'` usage line had its test file scored as an
issue description and refused.

## An unfetched SHA's refusal says to fetch — 2026-09-29

On the linear-mcp-strict canary, citecheck twice refused a merge SHA the agent cited seconds after
merging, before its clone had fetched it (`fafaeb1ab9`, `7252b44b38`). The refusal stays, and now
ends with "If one of these is a merge that just landed, run `git fetch origin` and call again."
The hook doesn't fetch, which would put the network on its hot path.

## clause_symmetry only warns on a linear-strict comment — 2026-09-25

A strict comment reports evidence, and "X happened, but Y has not" is often the whole finding. On
the canary, clause_symmetry refused such a comment twice and the agent cut a fact to get past it.
When it is cope's only hit on a strict comment, the comment posts and the hit comes back as a
warning. With any other cope hit, or on a description section, it refuses as before.

## A refusal no longer quotes cope saying the call proceeds — 2026-09-25

cope's note opens with a paragraph saying its hits are a warning and "the call proceeds", naming
the tool in the payload it was handed. Relayed inside a ticketvoice refusal, that told the agent
the opposite of what happened, and on a linear-strict call it named the official server's tool.
The paragraph is dropped; the hits and their advice are kept.

## A ticked item's citation gets its own budget — 2026-09-25

linear-strict counts rewording a Done when item as dropping it, so an item keeps the text it was
written with. On the canary, a 36-word item that passed when written was refused once its
14-word citation was added, with no way to fit both. A ticked item's text and its citation are
now each held to the 40-word line budget.

## A linear-strict comment gets 150 words — 2026-09-25

A comment through linear-strict is the log entry for evidence whose detail already lives in the
description. On the canary, 7 of 67 such comments ran over 120 words. Every cut kept its citations
except one, which dropped a PR number, and the cost was a retry on one comment in ten. Comments
through the official server keep 120.

## Judge linear-strict's section writes as sections — 2026-09-25

[linear-strict](https://github.com/justinstimatze/linear-strict) writes a ticket as named description
sections, patched one at a time: `set_state`, `comment` (text plus an optional patch) and
`create_issue`. Its hook used to pass each section in disguised as a `save_comment`, so an Observed
section got the comment's 120-word budget and its four-slot advice, and a rewrite of one section
could not be put back, which turned it into a refusal carrying the whole rewritten ticket.

ticketvoice now reads those three tools itself, on any MCP server whose name contains "linear".
A comment's text and each section are judged on their own. Cause, Fix and any other prose section
get 120 words with advice written for that section. Observed, Done when and Open questions are
lists that grow as evidence lands, so the section has no total; each line gets 40 words instead.
cope and basanite skip the list sections: on a canary replay of 71 real calls, every hit they made
on an Observed section read two evidence lines as one sentence. Citations are still checked there.
A rewrite of a prose section goes back into that section, with no agent tag, since the server heads
its own writes. `set_status` carries no new text and is left alone.

## Four fixes from live use — 2026-09-14 to 2026-09-22

- **The issue budget is 200 words, up from 150.** The impact line arrived after 150 was set, and it
  is written for a reader who can't open the file paths, so it can't be compressed the way the
  technical slots can. At 150, tickets had to choose between the mechanism and the impact.
- **The agent tag no longer hides the impact line.** An agent-written description starts with
  "🤖 ", so one that led with its impact read "🤖 Impact: …", and the impact check called it
  missing. The check now allows the tag in front, and the already-tagged test matches the emoji
  whatever follows it, which stops a second tag being added.
- **Linear writes are matched by tool name under any MCP server name.** Writes through a server
  registered as `linear-official` or `linear-full` matched nothing and went out unscored.
- **An auto-rewrite may not add or drop evidence, and says when it was stored.** A rewrite must
  carry exactly the original's SHAs, ticket ids, PR numbers, URLs and file paths, or it is dropped
  and the ordinary deny runs. A stored rewrite is disclosed with the text that was stored.

## Jira meets the impact line, citations, and retry escalation — 2026-09-08

Merging upstream v0.3.1 into the Jira branch made two decisions the merge could not dodge. Both
follow the kind a field already carries rather than the tracker it came from:

- The impact line and ground-truth citations run on whatever `extractProse` returns as the body —
  the last field, since a Jira create or edit appends title before body. A Jira `description` is an
  "issue description" the same way a Linear one is, so it now needs an `Impact:` line too. The
  summary never reaches either check, matching the boundary `siblingStdin` already draws.
- The retry sequence's anchor reads Jira's `issueIdOrKey` alongside Linear's `id`/`issueId`, so two
  Jira edits on different tickets in one session never share a counter — the bug upstream fixed for
  Linear would otherwise have reappeared on the third tracker. A fresh Jira create has no key yet
  and stays in the shared bucket, the same boundary as a fresh Linear issue.

The sibling forward keeps its Jira bridge inside upstream's new goroutine group: a summary-only call
still skips both subprocesses, and the citation check runs on the body regardless.
## Auto-rewrite flagged Linear writes instead of denying them — 2026-09-05

`FEEDBACK.md` (2026-09-04) named a real gap in the deny-and-retry design: the reason is supposed to
go to Claude, not a human, but sometimes the calling session asks the operator to fix the ticket by
hand instead of retrying — the earlier 3-attempt escalation narrows the window for that but can't
force it, since it's advisory text aimed at another agent's judgment, not a mechanical gate. For the
categories a rewrite can actually fix — over-budget length, a cope or basanite flag — `internal/
autorewrite` now makes one bounded call to fix the text itself before ever denying, then
re-validates the candidate against every check (not just the ones that triggered the rewrite) before
letting it through. Citations and the impact line stay deny-and-retry, deliberately: neither has a
correct auto-fix ticketvoice could guess.

Hand-rolled `net/http`, not the official Anthropic SDK — checked the SDK's own `go.mod` first and
found it pulls in ~50 transitive packages (AWS SDK v2, gRPC, protobuf, OpenTelemetry, two YAML
libraries, `testify`) for a project that's been stdlib-only since it started. `basanite/internal/
judge/cell.go` already solves this exact problem (a live, latency-sensitive, forced-tool-use
Anthropic call) with a hand-rolled request over `net/http`, so this follows that precedent instead —
same shape (explicit timeout, no retry, forced tool-use, ephemeral `cache_control`), a different
model (Sonnet 5 here, since this is generation, not cell.go's classification) and a bigger
`max_tokens` (cell.go's `512` was sized for a one-word verdict, not a full ticket body).

Two things caught only by testing against the real API, not assumed from `cell.go`'s example:

- `temperature: 0` (copied straight from `cell.go`) gets a `400: "temperature is deprecated for
  this model"` on `claude-sonnet-5` — current-generation models reject sampling params outright.
  `cell.go`'s Haiku model predates that; the field is dropped entirely here.
- The re-validation pass runs cope, basanite, and citecheck concurrently against the rewrite
  candidate, mirroring the hook's existing first-pass concurrency — a sequential re-check would
  stack on top of the rewrite call's own latency instead of overlapping it.

`internal/linearclient`'s token-resolution helpers moved to a new `internal/tokensrc` package so
`ANTHROPIC_API_KEY` and `TICKETVOICE_LINEAR_TOKEN` share one implementation instead of a second copy
of the same env-var/`.env`-walk/global-fallback chain.

On by default once `ANTHROPIC_API_KEY` resolves — the first check in this tool that spends real,
metered money automatically, without a per-write ask. `TICKETVOICE_NO_AUTOREWRITE` turns it off.

## Fix two citecheck false positives found on real, live ticket bodies — 2026-09-05

Both surfaced from a read-only audit of `aipotluck.org`'s cycle-3 tickets through the checks built
earlier the same day, and one was independently confirmed live by that project's own session
hitting the same bug class on a different ticket the same day:

- **File:line citations resolved only by exact path.** CUR-886 cited `` `auth.ts:294-303` `` — the
  real file is `web/src/lib/chat/server/auth.ts`, and citecheck flagged it as missing because it
  only ever checked the literal path given. `judgeFileLines` now falls back to a `git ls-files`
  basename search when the literal path misses, resolving a citation only when exactly one tracked
  file matches that basename — an ambiguous match (2+ files sharing it) fails open rather than
  guessing which one was meant.
- **The SHA check's 7-40 hex-character range caught non-SHA hex ids.** CUR-855 cited three 24-hex
  conversation ids that got misread as commit references. `judgeSHAs` now only treats a 40-char
  (full) or 7-12-char (realistic abbreviation) hex string as a plausible SHA candidate — the 13-39
  range is exactly where other systems' ids (24-char ObjectId-shaped, in this case) collide with the
  old range, and nobody hand-abbreviates a commit to an odd length in that gap.

**Known residual gap, not fixed here:** `aipotluck.org`'s own session hit a fresh case the length
fix doesn't cover — a 12-character `agent-service` task id, which falls inside the plausible
abbreviated-SHA range and still misreports as a nonexistent commit. Any short hex string is
genuinely ambiguous between a git SHA and some other system's id; there's no clean length-based fix
left for that case.

## Resolve TICKETVOICE_LINEAR_TOKEN from a config file, not just the env var — 2026-09-05

An env var only reaches the hook when it's set in whatever shell launched Claude Code — real for
one terminal, invisible to every other project's session, and to a hook wired into
`~/.claude/settings.json` and invoked fresh across every worktree with no shared shell at all.
`internal/linearclient.loadToken` now resolves the token the same way hindcast resolves
`ANTHROPIC_API_KEY` (`cmd_eval_api.go`'s `loadAPIKey`, confirmed a real cross-project convention —
its own doc comment says it mirrors slimemold's `internal/config.Load`): the env var first, then a
`.env` found by walking up from the call's `cwd`, then a global `~/.config/ticketvoice/.env`. The
global tier is the one that matters here, for the same reason it mattered to hindcast's
always-on judge — it's what lets one token resolve for every worktree under a project, not just
whichever one happens to have its own `.env`.

## Impact line, and ground-truth citation checks — 2026-09-05

Two new checks, from an adversarial panel review of 60 real Linear tickets against this gate:
neither a PM/exec reader nor whatever turns Linear search results into public release notes had a
reliable signal for "is this user-facing, and why," and nothing verified that a cited ticket id,
file:line, or SHA was real rather than stale or hallucinated.

The impact check went through a real design change before it shipped. The first draft asked a
ticket to declare its project in a fenced `yaml` block, matched against Linear's real
`project`/`projectMilestone` fields. That mechanism only existed to make the restatement
checkable — and stopped mattering once it was clear which project a ticket belongs to is already
tracked natively by Linear, readable directly by anything that wants it (a release-note agent
included), so the second draft dropped the whole restatement-and-match idea. What shipped is
narrower: an issue description (not a comment) needs one plain-language `Impact:` line, checked
for presence only, no fencing and no Linear lookup at all.

Ground-truth citations (`internal/citecheck`) verify a ticket id against Linear, a `file:line`
against the local filesystem, and a commit SHA against the local git repo — existence only, never
whether a *narrative* claim built on that citation is true, which needs real code-reading
judgment and is out of scope for a synchronous hook the same way it was ruled out of scope for the
impact line's own truth. Two things were verified live, not assumed, before either check's deny
path was written:

- Linear's actual not-found response: a bogus issue id comes back `data: null` with an `errors`
  entry whose `extensions.code` is `INPUT_ERROR` — a clean, distinguishable signal, not something
  that could be confused with an auth or rate-limit error, which get a different code and must
  never be read as "confirmed nonexistent."
- `git cat-file -e <sha>^{commit}` exits 128 both when `cwd` isn't a git repo at all, and when
  `cwd` is a repo but the cited SHA genuinely doesn't exist in it — indistinguishable from the
  exit code alone. Fixed by checking `git rev-parse --is-inside-work-tree` once per call first;
  only once that confirms a real repo does a `cat-file` failure mean "confirmed nonexistent."

A ticket-id citation also had to be told apart from ordinary jargon matching the same
`[A-Z]{2,10}-\d+` shape — `UTF-8`, `SHA-256`, `GPT-4`, `RFC-2119`, `COVID-19` all match it, and
Linear will honestly report `null` for every one of them, which would have denied a legitimate
write over incidental hyphen-and-digit text. Fixed by gating extraction on the workspace's real,
cached team keys (confirmed live against a real Linear workspace during development — a small,
stable set) — a candidate only counts if its prefix matches one of those.

Both checks fold into the existing `Judgment`/escalation machinery from the entry below: citations
are ground-truth facts, so — like the word budget — they're exempt from the 3-attempt escalation
and always deny; the impact line, being fixable by adding a sentence, stays inside the normal
escalation pool. This is also the hook's first real concurrency: `cope`, `basanite`, and the
citation checks' network/subprocess calls used to run one after another and now run together,
since none of that time needs to add up once each already bounds itself independently.

## Escalate a stalled deny instead of denying it forever — 2026-09-04

"Deny, and Claude rewrites and retries on its own" (below) held for the first retry and then didn't:
in practice Claude would sometimes give up after one denial and ask the operator to rewrite the
ticket by hand instead — the exact human-in-the-loop outcome the ask→deny change was meant to
close. Two changes, both scoped to the hook, not gh-write's own backstop (it never sees a session
id, only the body on its stdin, so it has nothing to key a retry sequence on):

- The reason's closing line named the fix but not the failure — "Cut it and call again" doesn't
  say what to refrain from. It now reads "Revise it and call again now — asking the operator to do
  the rewrite is the failure this reason exists to prevent," naming the choice that was actually
  going wrong.
- A flagged-but-in-budget write now tracks its own retry sequence — session, tool, and prose kind —
  in the new `internal/attemptstate` package, one small JSON file per sequence since a fresh hook
  process has no memory between calls. Attempt 2 names what changed since attempt 1 (cleared, still
  flagged, newly flagged, by cope/basanite rule or word id — see `budgetgate.ViolationIDs`, which
  parses those ids out of each sibling's own tally line). Attempt 3, if that set hasn't shrunk since
  attempt 2, lets the write through with an `additionalContext` note instead of denying a fourth
  time; a set that did shrink keeps denying, and the same check runs again at attempt 4. Being over
  budget is exempt — it's a hard limit, not a register a rewrite can talk its way past, so it always
  denies regardless of attempt count. See [When a deny repeats](README.md#when-a-deny-repeats).

The retry sequence's key was originally just session, tool, and kind — two unrelated tickets
posted back-to-back with the same tool in one session would have shared a counter, so a fresh
ticket's very first attempt could misread as a stalled one and get waved through early. plancheck's
`gate.go` had already hit the mirror-image version of this (resetting too eagerly on any plan-hash
change, looping an agent 6-8 times on an already-converged plan) and fixed it with a `PlanHash`
that anchors the reset to what actually changed. `attemptstate.Key` now carries the same kind of
anchor — a Linear `id`/`issueId`, or a gh-write target number parsed off the Bash command — so two
different tickets never share one sequence. A fresh create has no id yet on either surface, so it
stays in the shared, unprotected bucket the fix can't reach — the same boundary plancheck has for a
plan with nothing yet to hash.
## An edit is not a composition — 2026-09-01

A description-only `editJiraIssue` against an Epic was denied and handed the four-slot defect
template. Both signals the keying was built around were absent, and structurally so: `editJiraIssue`
has no `issueTypeName` in its schema at all, and labels ride along only when the caller means to
write them, which a description-only edit does not. It is the least-informed call this hook sees, and
the keying had been designed around the call that carries everything.

What the tool name already says is enough. An edit revises a document that has a shape; the writer is
not composing a defect report, and telling them to is wrong for every edit rather than only for an
Epic's. `[<tracker>.op:edit.<class>]` resolves below what the document is and above the bare class,
and its built-in entry is empty, so an edit with nothing else stated gets the count and stops.
`Operation` derives it from the tool rather than taking it as an argument, because the tool name is
where the fact lives.

Linear's patch-based `save_issue` is the same shape of operation and is not keyed, since its tool name
does not distinguish a patch from a full-content write.

## Key shape advice on the call's labels — 2026-09-01

`TICKETVOICE_TEMPLATE` was described as the handle on genre, and it is not one. It is read from the
hook's environment, so selecting a template means editing a session's `env` before the session
starts — which nobody does, making every named section unreachable in practice. Two shipped example
sections were dead configuration on that basis.

A label is reachable, because the call already carries it. `[<tracker>.label:<label>.<class>]` now
resolves ahead of the subtype, since a label is the finer signal: a `wayfinder:map` Epic and a plain
Epic are different documents and `issueTypeName` alone cannot say which. Labels come from
`additional_fields` on a create and `fields` on an edit, matched verbatim apart from case with their
separators intact, so a Jira label of `wayfinder:map` is the section `[jira.label:wayfinder:map.issue]`.
Keys are constructed and looked up whole rather than parsed, which is what makes a label containing
the separator unambiguous instead of merely tolerated. The `label:` prefix keeps the namespaces
apart, so a label named `bug` cannot be read as the Bug issue type.

Nothing here infers a genre, and that remains the constraint rather than a limitation to work around.
Both keys are fields the caller filled in before the hook ran. `TICKETVOICE_TEMPLATE` stays as the
session-wide override it always was, now documented as one.

Consequence: `Advice` takes labels variadically, so the two callers that have none are unchanged. A
`labels` value that is not an array of strings costs one lookup in the chain and nothing else.

## Bound the sibling notes, key advice on issue type, stop naming Linear — 2026-09-01

Three findings from the first live denial, a 936-word Jira Epic.

The reason was 4,342 bytes and 4,256 of them were cope's note, because cope restates a rule's
rationale once per violation and that Epic tripped one rule nine times. Every byte reaches Claude's
context on every denial, which is the argument that already capped the operator template file, and a
sibling note is the part that scales with the writing rather than being fixed. Notes are now bounded
in three passes: each line loses its tail, keeping the identifier a finding leads with; identical
lines collapse to one carrying a count; then the whole note is capped at 1 KiB with a marker. The
order decides which findings survive — capping alone kept nine copies of one rationale and dropped
`paragraph_uniformity` and `short_close`, the two rules that had fired once each. 4,342 bytes became
1,381 with nothing truncated.

Shape advice now resolves through `<tracker>.<subtype>.<class>` before `<tracker>.<class>`. That Epic
was a project map and was told to fill four defect-report slots, which a class-only key cannot tell
from a bug. `createJiraIssue` states `issueTypeName`, so `[jira.epic.issue]` is available without
anything inferring genre — the type is a field the caller filled in. Only a create carries it; an
edit would need the issue fetched, which this hook will not do.

Both siblings named Linear in a note about a Jira write. cope echoes the tool name it was handed and
basanite derives its label from the absent `file_path`, both reading the synthetic payload the bridge
builds. Naming the real tool in that payload is not available: measured the same day,
`cope-gate -pretool` returns no verdict at all for a tool name it does not know, an Atlassian one
included, so the bridge is what buys a verdict and correcting the note afterwards is what makes it
honest. The substitution is coupled to basanite's current wording and becomes a no-op if that
changes, which is the right failure — a stale rule leaves the note as it came.

Consequence: `budgetgate.Advice` takes a subtype, `""` where a tracker states none, and truncation is
rune-safe. A byte-offset slice through the em-dash both notes use produces mojibake in the text
Claude is being asked to act on.

## A budget per class, and shape advice that stops guessing genre — 2026-09-01

One `TICKETVOICE_MAX_WORDS` for every class could not express the problem it was being asked to
solve. Measured across 291 issues and 278 comments on one operator's Jira, the two fields drifted by
different multiples once agents began filing: description medians ran 129 words through 2024 and
2025 and 508 in 2026-Q3, comment medians 44 and then 302. Raising the shared variable far enough to
stop denying descriptions retires the comment check entirely. So each class now carries its own —
`TICKETVOICE_MAX_ISSUE_WORDS`, `TICKETVOICE_MAX_COMMENT_WORDS`, `TICKETVOICE_MAX_SUMMARY_WORDS` —
with the shared one demoted to the fallback it always was and the compiled defaults untouched.

The same measurement says the compiled defaults were never the problem. 150 sits between that
operator's pre-agent p50 of 129 and p75 of 192, and 120 between a comment p75 of 76 and p90 of 158.
Both are well-calibrated numbers for a human writing tickets. What changed was who was writing them,
which is a thing to configure rather than a default to move.

The denial itself no longer asserts a genre. It printed one four-slot defect-report template on every
rejection, whatever was being written — measured on 2026-08-31, a 1,246-word progress update was
denied and told to become a defect report. A progress update, a triage record and a verification log
are all legitimate comment bodies, and the hook cannot tell which it is holding. So the verdict is
now the count and the cap, which is never wrong, and shape advice comes from a table keyed
`<tracker>.<class>` that leaves the comment and summary classes empty. Every key carries the class
deliberately: a bare `[jira]` catch-all would hand the issue template back to a Jira comment. The
markdown-header nag moved behind the same gate, since telling a 160-word comment to carry fewer
sections is the same misfire in miniature.

`TICKETVOICE_TEMPLATE_FILE` names a file of headed sections, capped at 4 KiB because whatever it
holds reaches Claude's context on every denial. A missing or oversized file leaves the built-in table
standing and adds one line to the next denial saying so — the one abnormal path this tool does not
pass over in silence, on the grounds that an operator who set the variable expects it to work.
`TICKETVOICE_TEMPLATE` names a section outright for a session, which is the only handle on genre
anywhere in the tool, and it is the operator's rather than an inference.

Consequence: a `--check` run and a gh-write refusal both print advice through the same resolution, so
`make check-readme` still sees the four-slot template and a gh-write comment refusal no longer does.
Callers that want the old combined string append `budgetgate.Advice` to `budgetgate.Evaluate`
themselves; the two were separated so the caller decides whether a shape claim is warranted.

## Jira, as a third tracker — 2026-08-31

The Atlassian MCP's four prose-carrying write tools — `createJiraIssue`, `editJiraIssue`,
`addCommentToJiraIssue`, `addWorklogToJiraIssue` — now gate the same way Linear's do. What made this
more than a matcher line is that Jira's field names miss both siblings entirely: basanite reads a
flat `file_path`/`content`/`new_string`/`body`/`description` input, which has no case for
`commentBody` and cannot reach a level into `editJiraIssue`'s `fields.description`. Adding the Jira
tools to basanite's own matcher would fire it and find nothing. So the hook's forward is the only
path by which Jira prose reaches either binary, and it sends the body through
`budgetgate.LinearPayload` — the bridge gh-write already used — rather than the raw stdin.

A Jira create and edit each carry a title and a body, which is why extraction now returns a slice of
fields rather than the one field a Linear write ever has. Both are checked before anything is
reported, so a call over on both is denied once carrying both counts instead of making Claude find
the second on a retry. The summary has its own budget at 20 words, measured rather than chosen:
across 100 consecutively filed issues, length ran p50 11, p90 16, max 28, and a cap at the p90 would
have denied six of that hundred, four of which read as correctly sized. Its denial reason is its own
too — the count and the cap, nothing else. Told to fill the four-slot body template, Claude puts
markdown headers in a Jira title.

Every Jira prose field is typed `json.RawMessage`, not `string`, because the schema accepts either a
Markdown string or an ADF document object under `contentFormat`. Typed as a string, one ADF body
would fail the unmarshal for the whole call and take the summary check down with it. An ADF field
falls through as nothing to check, the same call this repo already makes on a Linear patch op list.

Consequence: `TICKETVOICE_MAX_SUMMARY_WORDS` is a second override, deliberately not riding on
`TICKETVOICE_MAX_WORDS` — giving a body room should not silently buy a 40-word title. The summary is
not forwarded to the siblings, matching Linear, whose title never is: cope scores paragraph
structure, which a one-line title standing in for a paragraph would skew. A create carrying only a
summary therefore reaches neither sibling and spawns no subprocess. The agent tag goes on the body
and never the summary, and on an edit that means `fields.description`, nested — a full description
replacement is a fresh post into a field, not a patch.

## Deny instead of ask on a flagged or over-budget write — 2026-08-29

`permissionDecisionReason` for `"ask"` is shown to the user, not Claude — confirmed against the
primary hooks doc before changing anything, not assumed. That made every flagged or over-budget
write a human's decision, forever: the reason for `"ask"` never reaches Claude at all. `"deny"`
reverses it — the reason goes to Claude, not a human — so a flagged Linear write now rewrites and
retries on its own, the same way gh-write's own refusal already worked. Both surfaces do the same
thing now, just at different points in the call's lifecycle: the hook's `deny` stops a Linear write
or a Bash-visible gh-write call before it runs; gh-write's own refusal (a pipe body, or anything the
hook couldn't see ahead of time) happens after, since gh-write is what the call already invoked.

Consequence: the tag on a flagged/over-budget write, added earlier today, no longer applies — a
denied call never executes, so there's nothing for `updatedInput` to tag. The tag now only appears
on the eventual `allow`, once a retry actually clears the gate. `TICKETVOICE_MAX_WORDS` is the only
override left; there's no per-ticket human approval anymore.

## Tag Linear writes too, via updatedInput — 2026-08-29

The agent tag (🤖) added to gh-write earlier today only covered GitHub — Linear writes went out
untagged, since ticketvoice's hook never had a place to inject anything: it could only allow, deny,
or ask, and none of those touch the content that actually reaches Linear. Verified against the
primary source (the actual hooks reference, not a summary) rather than assume either way:
`PreToolUse` supports
`updatedInput`, which replaces the tool's entire input object before it runs — not a merge, the
whole thing, so every field the hook doesn't parse (`id`, `teamId`, `priority`, whatever else a
real Linear call carries) has to round-trip untouched or the write breaks. That distinction is why
this wasn't a small change: tagging now means parsing `tool_input` as a generic
`map[string]json.RawMessage`, rewriting only the one field that carries prose, and re-marshaling
the rest byte-for-byte, rather than reconstructing a input from the two fields (`description`,
`body`) this hook already knew about.

Consequence: a clean, under-budget Linear write is no longer silent — it now returns
`permissionDecision: "allow"` with the tagged `updatedInput`, where before it returned nothing at
all. A flagged or over-budget write carries the tag in its `ask` response too, so what a human
approves is what actually gets tagged when they say yes. A patch (editing an existing description)
stays untagged — it's a diff against prose already tagged once, not a fresh post. `TICKETVOICE_NO_AGENT_TAG`
fully restores the old silent-on-clean behavior, not just the tag.

Verified against the reinstalled binary with a realistic payload carrying `id`/`teamId`/`title`/
`priority`/`labelIds` alongside `description` — every field but `description` came back byte-for-byte
identical in `updatedInput`.

Factored `AgentTag`/`AgentTagEnabled` into `internal/budgetgate` so gh-write's stdin rewrite and the
hook's `updatedInput` rewrite share one constant and one opt-out check instead of two.

## Cover Linear's diff-comment and diff-review tools — 2026-08-29

Raised while checking whether GitHub and Linear go through the same gates: this project isn't
connected to `mcp.linear.app`, so its live tool schema had to be checked from a project that is.
Two tools write prose in the same genre this hook already
claims to cover — issue/comment-adjacent — under names the two-tool matcher never learned:
`mcp__linear__save_diff_comment` (a comment on Linear's PR-review-thread object, distinct from
`save_comment`) and `mcp__linear__submit_diff_review` (review-summary prose on the same object).
Both carry the body in a `body` field, same shape as `save_comment`, so covering them was two
`prose()` cases plus two names added to the `~/.claude/settings.json` matcher, not new parsing.
Verified against the reinstalled hook binary: a 130-word body through each tool now asks, where
before it shipped silent.

Five more tools write prose Linear-side and stay uncovered on purpose, not by omission:
`save_status_update`, `save_document`, `save_project`/`save_initiative`, `save_milestone`,
`save_release`/`save_release_note`. Same reasoning as GitHub's release notes: a different genre of
writing than a ticket body, named explicitly in README.md rather than left implicit.

## Redirect support, a gh-write backstop, and an agent tag — 2026-08-29

Closes the second bypass named in the entry below, plus one that entry didn't even try to name.
`ghWriteProse` now also reads a `< file` redirect the same way it reads a heredoc — literal text,
no shell tokenizer, a path restricted to a safe literal alphabet (no `$VAR`, backtick, glob, or
process substitution) so an unresolvable target fails open instead of guessing. That closes the
redirect half of the old gap outright.

The pipe half (`cat notes.txt | gh-write issue create ...`) can't be closed the same way: seeing
what a pipe's upstream stage would produce means running it, and a text-matching `PreToolUse` hook
has no business doing that. So it isn't closed there — it's closed one layer down. `gh-write`
itself now runs the exact same word-budget/cope/basanite check the hook runs (`internal/budgetgate`,
a new package factored out of `main.go` so there's one implementation, not two kept in sync by
hand), on the real body bytes it just read off its own stdin, before it ever calls `gh`. That check
doesn't care how the bytes arrived, so it's the actual backstop for all three forms — heredoc,
redirect, pipe — not just the two the hook can see ahead of time. The tradeoff: the hook can return
`permissionDecision: "ask"` and let a human approve or edit before anything runs; gh-write finding
the same problem after the Bash call already executed can only refuse and exit non-zero, for Claude
to read and retry shorter. Verified against the real installed binaries, not just `go test` — an
over-budget body run through the built `gh-write` was rejected before `gh` was ever invoked, and the
rejection carried a real finding from the actual `cope-gate` on this machine, not a stub.

Also: every body gh-write sends is now prefixed with 🤖 by default, since it posts under the
operator's own GitHub account and a reader shouldn't have to already know that to tell. Off via
`TICKETVOICE_NO_AGENT_TAG`.

README.md's "the heredoc is the only path, not one convention among several" claim — the thing the
entry below declined to rewrite unilaterally — is gone; replaced with what's actually enforced now
that there's no remaining unenforced path.

## Close the &&-chain gap in gh-write matching — 2026-08-29

`ghWriteInvoke` required `gh-write` at the start of a physical line: `(?m)^\s*gh-write\s+...`.
Verified against the built binary, not just the regex read: `cd /some/repo && gh-write issue
create --title X <<'EOF'` with a 220-word body — a correct heredoc, an ordinary shell habit, no
evasion intent — got zero check. `ghWriteInvoke` is now anchored on `\b` instead of line start, so
a preceding `&&`/`;`/`|` chain no longer hides the call. `TestGhWriteProseExtractsHeredocBody` gained
the chained case as a regression test.

This closes one of two verified bypasses, not both. The other is structural, not a regex bug:
`gh-write`'s own `validate()` blocks the `--body`/`--body-file` flags, but a subprocess cannot tell
a heredoc from a `<` redirect or a `|` pipe on its own stdin — bash implements all three the same
way on fd 0. `gh-write issue create --title X < body.txt` runs fine and stays invisible to
`ghWriteProse`, which only recognizes the heredoc-marker pattern. README.md's claim that the
heredoc is "the only path, not one convention among several" is true of the CLI flags gh-write
checks and not true of stdin's actual origin — named here rather than rewritten unilaterally,
since the fix (teach `ghWriteProse` to also read a referenced file or the preceding pipe stage) is
real new parsing surface, not a one-line change like this entry's. Both closed two entries later.

The hook binary is wired globally in `~/.claude/settings.json`, not scoped to any one project, so
this was live on every project's Bash calls, not just the one where it was found.

## GitHub coverage, via a new gh-write wrapper — 2026-08-28

Raised while working on a project tracked on GitHub rather than Linear: everything this repo
covered was Linear-only, so a `gh issue create`/`gh pr create` call carrying an over-length or
tic-flagged body shipped with nobody watching it at all.

Not a matcher addition. `PreToolUse` for a Bash call hands this hook `tool_input.command` — the
raw shell string, not parsed argv — and a `gh issue create --title "..." --body "..."` line can't
be reliably read back out of that: `--body`/`--body-file`/`--notes`/`--notes-file` differ across
`issue`/`pr`/`release` and `create`/`comment`/`edit`, each with its own quoting, and a wrong
extraction doesn't fail open the way an unparseable Linear call does — it can grab the wrong span
(a `--title` instead of a `--body`) and report a plausible, wrong verdict.

Added `cmd/gh-write` instead: a thin wrapper over `gh issue`/`gh pr` that refuses `--body`,
`-b`, `--body-file`, `-F` outright and takes the body from stdin only — a quoted heredoc in
practice, e.g. `gh-write issue create --title T <<'EOF' ... EOF`. Everything else passes straight
through to `gh` unchanged. That turns "find a body in an arbitrary shell command" into "find a
fixed CLI grammar followed by a heredoc," which is a plain string search
(`ghWriteProse`/`extractProse` in `main.go`) — no shell tokenizer, and the failure mode for a
Bash command that isn't a gh-write call, or whose heredoc this can't find, is "nothing to check,"
matching Linear's existing unparseable-input behavior.

Covers `issue`/`pr` × `create`/`comment`/`edit` — matching what this hook already covers on
Linear (issues and comments), not release notes, which read as a changelog rather than a ticket
and aren't shaped for a 150-word prose budget.

Wired: `ticketvoice`'s own `PreToolUse` matcher gained `|Bash` (`~/.claude/settings.json`) — cheap
for every other Bash call, since `ghWriteProse` returns immediately when the command isn't a
gh-write invocation. `Makefile`'s `build`/`install` now also build `gh-write`. Verified against the
real `PreToolUse` JSON shape, not just the exported functions: an over-budget `gh-write issue
create` call through `ticketvoice`'s stdin path correctly returns `permissionDecision: "ask"`; an
under-budget one and an unrelated `ls -la` both return nothing.

## Basanite wired the same way — 2026-08-28

The previous entry left basanite out: `writecheck` dedupes against a per-session seen-set file, so a
second caller checking the same call right after Claude Code's own dispatch to basanite's registered
hook would find every word already marked seen and get nothing back. Raised with basanite's
maintainer directly rather than worked around; they agreed the same day. Commit
`157bb8b` adds `writecheck -no-dedup`, which skips the seen-set filter and the seen-set write
entirely — `report.StateDir()` itself is only called on the deduped path now, so `-no-dedup` creates
no state at all. The registered hook's own deduped, once-per-session behavior is unchanged; this is
strictly additive.

`judgeCope` and `judgeBasanite` are now both thin wrappers over one `judgeSibling(bin, args, raw)` —
same wire shape in (raw stdin) and out (`hookSpecificOutput.additionalContext`) for both. Verified
against both real binaries together, not just stubs: a ticket carrying "load-bearing," well inside
the 150-word budget, now correctly gets `permissionDecision: "ask"` carrying findings from *both*
siblings — cope's own `load_bearing` voicing rule and basanite's vocabulary-tic report, independently,
from two different mechanisms. Also verified two consecutive `writecheck -no-dedup` calls against the
same text both report the finding, and confirmed no `written-*` seen-set file appears under
basanite's state dir after either call.

This closes the hole named in the very first entry below: a within-budget ticket carrying a flagged
tic no longer ships with nobody forced to look. Both siblings' own registered hooks keep their
existing behavior unchanged — this hook calling them a second time, directly, changes nothing about
what basanite's or cope's own hook shows the assistant.

## Call cope directly, gate on its verdict too — 2026-08-28

The "Discussed and not built" entry below declined this, on the grounds that reading a sibling's
finding would need a correlation key and a hook-ordering guarantee across three independently-
versioned tools. That objection assumed ticketvoice would have to read cope's or basanite's output
*after* Claude Code dispatched to them separately — file, `additionalContext`, whatever channel,
arriving in whatever order hooks fire in. It doesn't have to. `runHook` now forwards its own raw
stdin — the exact bytes Claude Code sent it — to `cope-gate -pretool` as a subprocess and reads the
verdict back directly, inside its own process, before it decides anything. No correlation key, no
ordering dependency: it's not reading another hook's output, it's running the same binary that hook
runs, on the same input, itself.

This is safe specifically because `cope-gate -pretool` writes no session state — its own doc comment
says so ("Per-write feedback repeats. That is the correct amount."). Two independent callers scoring
the same text land on the same answer. Verified against the real binary, not just a stub: cope's own
`TestExternalLaneKeepsTheVoicingRules` fixture (`"Row loss on cursor reset. The sync drops every row
written after the upstream cursor rewinds..."`) is 34 words, nowhere near the 150-word budget, and
now correctly comes back `permissionDecision: "ask"` carrying cope's `labelled_opening` finding —
the exact case the previous entry named and left open.

Basanite is not wired the same way, and not because the idea doesn't apply — it's a real,
newly-found blocker. `writecheck` dedupes against a per-session seen-set file: the first caller to
run it for a given call marks the words seen, and a second caller checking the same text right after
sees nothing new. Claude Code already dispatches to basanite's own registered hook on this same tool
matcher; ticketvoice calling `writecheck` too would race that hook for the same state file, and
whichever ran second would silently get an empty result. Raised with basanite directly rather than
worked around quietly — a stateless check path resolves it cleanly if basanite wants to add one.

## Gate the docs through the gate — 2026-08-28

Cope generates and gates its own README through cope-gate (`make readme`, `make check-readme` —
`cope-gate --check README.md`). Effigy writes its README through its own Layer 2
(`generate_readme.py`, from a test-fixture card). Neither convention transfers whole: ticketvoice
has no LLM in its loop and nothing to generate, and its rule is a length budget, not a style check —
gating the full README against a 150-word issue budget would fail by design, since a README is
supposed to be longer than a ticket.

What transfers is the check half, narrowed to the one paragraph actually written in ticket-body
register: the Why section. `main.go` gained a `--check <file|-> [-field issue|comment]` mode that
runs the exact `evaluate()` function the hook runs — not a reimplementation — against a file or
stdin. `make check-readme` extracts the Why section between its `## ` markers and pipes it through
`--check -`. Wired into both `hooks/pre-commit` (blocking, same tier as `go test`) and `ci.yml`.

Verified: `main_test.go`'s `TestRunCheckAcceptsReadmeWhySection` reads README.md directly and reruns
the same check the Makefile target runs, so a future edit to the Why section that pushes it over 150
words fails a unit test, not just a pre-commit hook someone could `--no-verify` past.

## Mechanism vs. policy — 2026-08-28

Both sibling tools shipped their own Linear coverage since yesterday's entry. Basanite's dedup fix
(`10bb9c0`, v0.10.0) landed the same day this entry was written. Cope added `cope-gate --pretool`
(`70b319a`), a new `PreToolUse` entry over the same five `mcp__linear__save_*` tools, scoring
voicing and structure the same `internal/scan` path already applies to a chat reply.

Both chose the same posture ticketvoice was built to not have: `additionalContext`, no
`permissionDecision`, and both said so on purpose rather than by default. Cope's own reasoning —
gating a Linear write harder than it gates its own chat output at `Stop`, where `--block` is off,
would invert the tool. Basanite's writecheck reasoning matches. Neither is a gap; both are a
considered stance about what a general-purpose detector should default to for everyone who runs it.

That leaves ticketvoice as the only one of the three that can hold a call for a human to see before
it posts. Not by having more coverage — it still knows nothing but a word count — but by being the
one piece on this surface whose entire job is deciding whether a human needs to look, which is a
different question from whether something is wrong with the prose.

Discussed and not built: ticketvoice reading cope's and basanite's findings directly and deciding
whether to block on them, instead of only on word count. That's the fix for the gap the previous
entry named and declined to patch around — a within-budget ticket carrying a flagged tic still
ships today with nobody forced to look, same as before any of this. It's a real feature, not a
relay: cope and basanite would each need to write a per-call finding somewhere keyed to the specific
tool call, and Claude Code does not currently promise the hook-ordering guarantee ticketvoice would
need to read it before deciding. Three independently-versioned tools would need to agree on that
protocol before any code moves. Not started.

## Considered and declined — 2026-08-27

Basanite's `writecheck` hook dedupes each flagged tic to one mention per session, so a word already
named early in a long session goes silent for the rest of it — including inside a Linear ticket
body. A real case: "load-bearing" was named once by basanite at session start, then a Linear comment
carrying it 40+ turns later got no warning from basanite at all. It was caught only because that
comment also happened to be over this tool's own word budget, so its "ask" reason text put the full
comment in front of a human, who spotted the word by eye.

Considered: read basanite's report inside ticketvoice and list its flagged terms in the "ask" reason
whenever a save_issue/save_comment call is over budget anyway, since a human is already reading that
text at that moment. Declined.

The near-miss only worked because the comment was *also* over budget — coincidence, not design. The
addition would inherit exactly that coincidence: it fires only on the intersection of "over word
budget" and "basanite has this word un-deduped," so the common failure — a within-budget ticket
carrying a stale flagged term — ships exactly as silently as it does today. It decorates one lucky
branch of the bug rather than fixing the mechanism.

It would also buy real coupling for that unreliable payoff: reading basanite's `report.json` and
state dir, replaying its swap-matching (fenced-block skip, inflected-form matching) and its own
per-session "seen" bookkeeping, ties this tool's output to basanite's report schema from then on.
That's the phrase-level awareness this tool's own header disclaims, imported to catch a case it will
usually still miss.

Basanite already covers `mcp__linear__save_issue` and `mcp__linear__save_comment` directly, on its
own PreToolUse registration, independent of ticketvoice — it does not need a relay. What it lacks is
a human-facing channel for those two calls specifically: `writecheck` reports through
`additionalContext` (assistant-facing, invisible to a human), because its `display` hook — the piece
that would put a flagged word in front of a person — only rewrites screen text, and a Linear ticket
goes from `tool_input` straight to Linear with no screen in between. Basanite's own README already
names this gap in its hook table. The fix belongs there: a write with no display-hook equivalent
behind it — a persistent, externally-visible artifact, not an ephemeral chat line — should skip the
per-session dedup and return `permissionDecision: "ask"` the way a first-time flag would. That's a
policy change inside basanite's own dedup logic, not a text-relay job for a sibling tool built to
count words.

No functional change in this repo. Version stays at v0.1.0.

## v0.1.0 — 2026-08-04

First cut. A PreToolUse hook holding Linear ticket prose to a word budget: 150 words for an issue
description, 120 for a comment, fenced code excluded. Over budget it returns `permissionDecision:
"ask"` with the count and the four slots, so a genuinely long ticket stays possible and the
assistant cannot wave its own gate through. Silent when inside the budget.

Written because the register note alone didn't hold — "concise, pragmatic staff engineer" was in
force, and ticket bodies still ran long anyway, more than once. A register is a taste, and a taste
can be talked past; a word count is a limit, and it can't.
