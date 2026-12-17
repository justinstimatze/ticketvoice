// ticketvoice is a Claude Code PreToolUse hook that gates ticket prose — Linear, Jira and GitHub —
// through cope, basanite, and a word budget before it posts.
//
// A memory saying "write like a pragmatic staff engineer" held, and tickets still ran long anyway —
// a memory is a taste, and a taste can be talked past mid-generation without ever registering as a
// violation. cope and basanite replace the taste with an actual read of the prose; the word budget
// below catches what neither of them scores: sheer length.
//
// Silent when the body clears all three. Otherwise it returns permissionDecision "deny" — the reason
// goes to Claude, not a human, so Claude retries on its own instead of paging anyone.
// Every budget is overridable ahead of time, never decided per ticket: TICKETVOICE_MAX_ISSUE_WORDS,
// TICKETVOICE_MAX_COMMENT_WORDS and TICKETVOICE_MAX_SUMMARY_WORDS per class, TICKETVOICE_MAX_WORDS
// as the shared fallback. A denial states the count and the cap; shape advice is separate and comes
// from a template keyed on tracker and class, since the hook cannot know a body's genre — see
// internal/budgetgate/template.go.
//
// Two sibling tools watch the same Linear writes — basanite (vocabulary tics) and cope (voicing and
// structure) — and both, independently, chose never to block on their own: additionalContext only.
// This hook closes that by calling both directly, forwarding to cope-gate -pretool and
// basanite writecheck -no-dedup and gating on their verdicts too, not just the budget — see
// judgeCope and judgeBasanite. A Linear or Bash call is forwarded verbatim; a Jira call is in no
// shape either sibling can read, so siblingStdin bridges it.
//
// A denial that never changes is a loop, not a gate: internal/attemptstate tracks how many times
// in a row the same session has had the same write denied on a flagged-but-in-budget body, and if
// three attempts in a row show no shrink in what's flagged, the third one lets the write through
// with a note rather than denying it again. Being over budget is exempt from this — it's the one
// check meant to be a hard limit, not talked past by attempt count. See CHANGELOG.md.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/justinstimatze/ticketvoice/internal/attemptstate"
	"github.com/justinstimatze/ticketvoice/internal/budgetgate"
	"github.com/justinstimatze/ticketvoice/internal/citecheck"
	"github.com/justinstimatze/ticketvoice/internal/ghcmd"
	"github.com/justinstimatze/ticketvoice/internal/impactline"
	"github.com/justinstimatze/ticketvoice/internal/linearclient"
	"github.com/justinstimatze/ticketvoice/internal/releasenote"
)

var version = "dev"

// buildVersion resolves the version from ldflags, then the module's own build info, then vcs
// metadata, then "dev". See the go-cli-versioning note: the git tag is the source of truth and a
// hand-maintained const drifts from it.
func buildVersion() string {
	if version != "dev" {
		return version
	}
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return version
	}
	if v := bi.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	rev, dirty := "", false
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return version
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	if dirty {
		return rev + "-dirty"
	}
	return rev
}

// linearTools are the official Linear MCP server's write tools. Claude Code names an MCP tool
// `mcp__<server>__<tool>`, and <server> is whatever the local config calls it — `linear`,
// `linear-official`, anything — so matching the server segment breaks on a rename (it did: every
// write through `linear-official` went unscored). The tool segment is Linear's own and stable, so
// match on that and treat any server name as the canonical `mcp__linear__` form.
var linearTools = map[string]string{
	// The official server (mcp.linear.app).
	"save_issue": "save_issue", "save_comment": "save_comment",
	"save_diff_comment": "save_diff_comment", "submit_diff_review": "submit_diff_review",
	// @tacticlaunch/mcp-linear, which carries the same prose in the same fields — `description` on
	// an issue, `body` on a comment — so each maps onto the official tool whose checks already fit.
	"linear_createIssue": "save_issue", "linear_updateIssue": "save_issue",
	"linear_createComment": "save_comment", "linear_updateComment": "save_comment",
}

// canonicalTool maps `mcp__<any server>__<linear write tool>` onto the `mcp__linear__` form the
// checks below are written against.
func canonicalTool(tool string) string {
	rest, ok := strings.CutPrefix(tool, "mcp__")
	if !ok {
		return tool
	}
	i := strings.LastIndex(rest, "__")
	if i < 0 {
		return tool
	}
	if canonical, ok := linearTools[rest[i+2:]]; ok {
		return "mcp__linear__" + canonical
	}
	return tool
}

// unwrapExecuteWrite turns a Rovo executeWrite call into the direct call it stands for, so the Jira
// path below never has to know about the wrapper. Since 2026-11-02 Rovo exposes only a few primary
// tools and routes the rest through `executeWrite {name, cloudId, inputs}`, and the worklog tool is
// one of the rest. The returned tool keeps the caller's server segment, `mcp__<server>__<name>`,
// so a denial names the operation rather than the wrapper.
//
// ok is false for anything that is not executeWrite or whose `name` is not a Jira prose method
// (createJiraIssueLink, watchJiraIssue): those pass through untouched, as before. cloudId sits on
// the wrapper, not in `inputs`; nothing on the Jira path reads it. executeDestructive is left out
// on purpose: a delete carries no prose.
func unwrapExecuteWrite(tool string, raw json.RawMessage) (string, json.RawMessage, bool) {
	server, ok := strings.CutSuffix(tool, "__executeWrite")
	if !ok || !strings.HasPrefix(server, "mcp__") {
		return tool, raw, false
	}
	var w struct {
		Name   string          `json:"name"`
		Inputs json.RawMessage `json:"inputs"`
	}
	if json.Unmarshal(raw, &w) != nil || w.Name == "" {
		return tool, raw, false
	}
	inner := server + "__" + w.Name
	if budgetgate.Vendor(inner) != "jira" {
		return tool, raw, false
	}
	return inner, executeWriteInputs(w.Inputs), true
}

// executeWriteInputs normalises the wrapper's `inputs` to a JSON object. A connector may send it
// as a string holding the object, and a malformed call may omit it or send null; the last two
// become an empty object, which carries no prose and so passes untouched.
func executeWriteInputs(raw json.RawMessage) json.RawMessage {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		raw = json.RawMessage(s)
	}
	if jsonMap(raw) == nil {
		return json.RawMessage(`{}`)
	}
	return raw
}

// rewrapExecuteWrite puts a tagged `inputs` back into the original executeWrite object. Claude
// Code's updatedInput replaces the whole tool_input, so `name` and `cloudId` must round-trip.
// Returns nil (no rewrite) if the original can't be read back, the same fail-open as taggedInput.
func rewrapExecuteWrite(outer, inputs json.RawMessage) json.RawMessage {
	var obj map[string]json.RawMessage
	if json.Unmarshal(outer, &obj) != nil {
		return nil
	}
	// A stringified `inputs` goes back as a string, the form the caller sent.
	var was string
	if json.Unmarshal(obj["inputs"], &was) == nil {
		str, err := json.Marshal(string(inputs))
		if err != nil {
			return nil
		}
		inputs = str
	}
	obj["inputs"] = inputs
	out, err := json.Marshal(obj)
	if err != nil {
		return nil
	}
	return out
}

type hookInput struct {
	SessionID string          `json:"session_id"`
	ToolName  string          `json:"tool_name"`
	ToolInput json.RawMessage `json:"tool_input"`
	Cwd       string          `json:"cwd"`
}

type linearInput struct {
	Description string `json:"description"`
	Body        string `json:"body"`
	Patch       []struct {
		NewString string `json:"new_string"`
		Text      string `json:"text"`
	} `json:"patch"`
}

// jiraInput is the Atlassian MCP's shape across the four write tools this hook watches. Every
// prose field is json.RawMessage rather than string deliberately: `description` and both
// `commentBody` fields accept either a Markdown string or an ADF document object, chosen by the
// call's contentFormat, so typing them as string would make one ADF body fail the unmarshal for
// the whole call and lose the summary check with it. jsonString yields "" for anything that isn't
// a string, which drops an ADF field through as "nothing to check" while the plain-string fields
// on the same call are still read. Walking an ADF tree for its text leaves is left undone, the
// same call the repo already makes on a Linear patch op list.
type jiraInput struct {
	// IssueTypeName is the caller's own statement of what it is filing — Epic, Bug, Task. It keys
	// shape advice (budgetgate.Advice) so a project map is not told to become a defect report, and
	// it is the one genre signal in the payload that is stated rather than inferred. Only a create
	// carries it; an edit would need the issue fetched, which a PreToolUse hook will not do.
	IssueTypeName json.RawMessage `json:"issueTypeName"`
	Summary       json.RawMessage `json:"summary"`
	Description   json.RawMessage `json:"description"`
	CommentBody   json.RawMessage `json:"commentBody"`
	// Comment is addOrEditJiraIssueWorklog's body field; every other Jira write uses commentBody.
	Comment json.RawMessage `json:"comment"`
	Fields  json.RawMessage `json:"fields"`
	// AdditionalFields is where the Atlassian MCP puts everything without its own parameter, labels
	// among them; an edit puts the same thing under Fields. Labels key shape advice, so a
	// `wayfinder:map` Epic can be told something a plain Epic is not.
	AdditionalFields json.RawMessage `json:"additional_fields"`
}

// jsonMap reads an object-typed field leniently: anything that is not a JSON object yields nil, so
// one wrong-typed key costs only what that key carried and never fails the whole call's parse,
// which would leave the summary and body unchecked.
func jsonMap(raw json.RawMessage) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return m
}

// jiraLabels reads the call's labels from wherever this tool put them — `additional_fields` on a
// create, `fields` on an edit. Anything that is not an array of strings yields none, which costs a
// key in the advice chain and nothing else.
func jiraLabels(in jiraInput) []string {
	for _, src := range []map[string]json.RawMessage{jsonMap(in.AdditionalFields), jsonMap(in.Fields)} {
		raw, ok := src["labels"]
		if !ok {
			continue
		}
		var labels []string
		if json.Unmarshal(raw, &labels) == nil && len(labels) > 0 {
			return labels
		}
	}
	return nil
}

type bashInput struct {
	Command string `json:"command"`
}

// proseField is one checkable field out of a single tool call. A Jira create or edit carries two
// independent ones — a title under its own budget and a body under another — which is why
// extraction returns a slice rather than the one field a Linear write ever has.
type proseField struct {
	Text string
	Kind string
	// Subtype and Labels are the tracker's own statements about what is being written. Both are the
	// same on every field of a call — a create's title and body are part of one Epic — carried per
	// field so the advice lookup has them where the budget verdict already is.
	Subtype string
	Labels  []string
	Budget  int
}

type hookOutput struct {
	HookSpecificOutput struct {
		HookEventName            string          `json:"hookEventName"`
		PermissionDecision       string          `json:"permissionDecision"`
		PermissionDecisionReason string          `json:"permissionDecisionReason,omitempty"`
		UpdatedInput             json.RawMessage `json:"updatedInput,omitempty"`
		AdditionalContext        string          `json:"additionalContext,omitempty"`
	} `json:"hookSpecificOutput"`
}

// prose pulls the human-readable field for the tool being called, and the budget that applies to it.
// A patch is counted on its inserted text only: the rest of the body is not being rewritten.
func prose(tool string, raw json.RawMessage) (text string, budget int, kind string) {
	var in linearInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", 0, ""
	}
	switch budgetgate.Method(tool) {
	case "save_issue":
		if in.Description != "" {
			return in.Description, budgetgate.IssueBudget, "issue description"
		}
		var b strings.Builder
		for _, p := range in.Patch {
			b.WriteString(p.NewString + " " + p.Text + " ")
		}
		if s := strings.TrimSpace(b.String()); s != "" {
			return s, budgetgate.IssueBudget, "issue description patch"
		}
	case "save_comment":
		if in.Body != "" {
			return in.Body, budgetgate.CommentBudget, "comment"
		}
	case "save_diff_comment":
		if in.Body != "" {
			return in.Body, budgetgate.CommentBudget, "diff comment"
		}
	case "submit_diff_review":
		if in.Body != "" {
			return in.Body, budgetgate.CommentBudget, "diff review"
		}
	}
	return "", 0, ""
}

// jsonString reads a prose field that the Atlassian schema types as "string or ADF object".
// Anything that is not a JSON string — an ADF document, a null, an absent key — yields "".
func jsonString(raw json.RawMessage) string {
	var s string
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// jiraProse pulls every prose field a Jira write carries, each under the budget for its own kind.
// A create and an edit both carry a title and a body, checked in one pass so that a call over on
// both is denied once with both counts, rather than making Claude discover the second on a retry.
//
// editJiraIssue nests everything under `fields`, keyed by Jira field name, which is why that one
// reads a map instead of named struct fields — an edit is also the call most likely to touch no
// prose at all (a label, an assignee, a resolution), and one that touches none yields nothing and
// leaves the hook silent.
func jiraProse(tool string, in jiraInput) []proseField {
	var out []proseField
	labels := jiraLabels(in)
	issueType := jsonString(in.IssueTypeName)
	fields := jsonMap(in.Fields)
	add := func(text, kind string, budget int) {
		if text != "" {
			out = append(out, proseField{
				Text: text, Kind: kind, Subtype: issueType, Labels: labels, Budget: budget,
			})
		}
	}
	switch budgetgate.Method(tool) {
	case "createJiraIssue":
		add(jsonString(in.Summary), "summary", budgetgate.SummaryBudget)
		add(jsonString(in.Description), "issue description", budgetgate.IssueBudget)
	case "editJiraIssue":
		add(jsonString(fields["summary"]), "summary", budgetgate.SummaryBudget)
		add(jsonString(fields["description"]), "issue description", budgetgate.IssueBudget)
	// An edit (commentId or worklogId set) replaces the whole body, so it is checked like a new post.
	case "addCommentToJiraIssue", "addOrEditJiraIssueComment":
		add(jsonString(in.CommentBody), "comment", budgetgate.CommentBudget)
	case "addWorklogToJiraIssue":
		add(jsonString(in.CommentBody), "worklog comment", budgetgate.CommentBudget)
	case "addOrEditJiraIssueWorklog":
		add(jsonString(in.Comment), "worklog comment", budgetgate.CommentBudget)
	}
	return out
}

var (
	// Exactly two groups, always both set: ghWriteProse slices them unconditionally, so an
	// alternation that leaves one unset would panic, and a panicking hook blocks the call. A pair
	// gh-write itself refuses (comment create) is scored here and then refused by gh-write.
	ghWriteInvoke = regexp.MustCompile(`\bgh-write\s+(issue|pr|comment)\s+(create|comment|edit|review|reply)\b`)
	heredocOpener = ghcmd.HeredocOpener
)

// maxRedirectBytes caps how much of a `< file` redirect target ghWriteProse will read. A ticket
// body is words, not megabytes; anything bigger isn't a body this gate needs to look at.
const maxRedirectBytes = 2 << 20

// redirectPathByte is the literal-path alphabet ghWriteProse trusts for a `< file` redirect: no
// $VAR, no backtick, no glob, no process substitution — the same "text, not shell semantics"
// limit that keeps the heredoc match honest without a real tokenizer.
func redirectPathByte(b byte) bool {
	switch {
	case b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z', b >= '0' && b <= '9':
		return true
	}
	switch b {
	case '/', '.', '_', '-':
		return true
	}
	return false
}

// findRedirectPath looks for a plain `< path` input redirect in a gh-write invocation's tail —
// the case the heredoc marker doesn't cover. `<<` (heredoc) and `<(` (process substitution) are
// skipped, not matched. Anything after `<` that isn't a literal path falls through to ok=false.
func findRedirectPath(rest string) (path string, ok bool) {
	for i := 0; i < len(rest); i++ {
		if rest[i] != '<' {
			continue
		}
		if i+1 < len(rest) && (rest[i+1] == '<' || rest[i+1] == '(') {
			i++
			continue
		}
		j := i + 1
		for j < len(rest) && (rest[j] == ' ' || rest[j] == '\t') {
			j++
		}
		k := j
		for k < len(rest) && redirectPathByte(rest[k]) {
			k++
		}
		if k > j {
			return rest[j:k], true
		}
	}
	return "", false
}

// ghWriteProse finds a gh-write invocation (see cmd/gh-write) in a Bash command string and
// extracts the body that follows it — a heredoc, a --body-file, or a `< file` redirect — with the budget kind
// that applies. gh-write refuses --body/--body-file, so an inline body is never a quoted, escaped
// argument: it's either literal heredoc text this can string-search for, or a plain file this can
// read, both without a shell tokenizer. cwd resolves a relative redirect path; pass "" when it's
// unknown and only an absolute path will be followed. Returns ok=false for any Bash command that
// isn't a gh-write call, or whose body this can't find, and the caller must treat that as
// "nothing to check," not "block" — same as an unparseable Linear call. A pipe-sourced body
// (`... | gh-write ...`) is deliberately not handled here: seeing what a pipe's upstream stage
// would produce means running it, and a text matcher has no business doing that — see gh-write's
// own budgetgate call for the backstop that covers this case instead.
func ghWriteProse(command, cwd string) (text, kind string, budget int, ok bool) {
	// Only a gh-write that is the command being run counts: the phrase inside a quoted string or
	// another command's heredoc body is text about gh-write, not a call to it.
	var inv []int
	for _, m := range ghWriteInvoke.FindAllStringSubmatchIndex(command, -1) {
		if ghcmd.InCommandPosition(command, m[0]) {
			inv = m
			break
		}
	}
	if inv == nil {
		return "", "", 0, false
	}
	object := command[inv[2]:inv[3]]
	verb := command[inv[4]:inv[5]]
	kind, budget = budgetgate.Classify(object, verb)
	rest := command[inv[1]:]

	if open := heredocOpener.FindStringSubmatchIndex(rest); open != nil {
		delim := rest[open[4]:open[5]]
		bodyStart := open[1]
		closer := regexp.MustCompile(`(?m)^[ \t]*` + regexp.QuoteMeta(delim) + `[ \t]*$`)
		loc := closer.FindStringIndex(rest[bodyStart:])
		if loc == nil {
			return "", "", 0, false
		}
		text = strings.TrimSuffix(rest[bodyStart:bodyStart+loc[0]], "\n")
		return text, kind, budget, true
	}

	// gh-write prefers --body-file over stdin, so the hook must too. `--body-file -` is stdin.
	path, found := findBodyFile(rest)
	if !found || path == "-" {
		path, found = findRedirectPath(rest)
	}
	if !found {
		return "", "", 0, false
	}
	if !filepath.IsAbs(path) && cwd != "" {
		path = filepath.Join(cwd, path)
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Size() > maxRedirectBytes {
		return "", "", 0, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", 0, false
	}
	return string(data), kind, budget, true
}

// bodyFileFlag matches gh-write's `--body-file FILE`, `--body-file=FILE` and `-F FILE`, with the
// same literal-path alphabet as redirectPathByte. The trailing boundary keeps `tmp/$X` from
// matching as `tmp/`.
var bodyFileFlag = regexp.MustCompile(`(?:^|\s)(?:--body-file(?:=|[ \t]+)|-F[ \t]+)([A-Za-z0-9/._-]+)(?:\s|$)`)

// findBodyFile looks for gh-write's --body-file flag in a gh-write invocation's tail. It only
// looks at the invocation's own line: a later line is a different command. When the flag repeats
// the last one wins, as it does in gh and in gh-write's own takeBodyFile, so the hook scores the
// file gh-write will actually post.
func findBodyFile(rest string) (path string, ok bool) {
	if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
		rest = rest[:nl]
	}
	for {
		m := bodyFileFlag.FindStringSubmatchIndex(rest)
		if m == nil {
			return path, ok
		}
		path, ok = rest[m[2]:m[3]], true
		// Resume at the end of the path, not the match: the match consumes the whitespace the next
		// flag needs in front of it.
		rest = rest[m[3]:]
	}
}

// extractProse dispatches on the calling tool, one tracker per branch: Linear's MCP tools carry a
// structured description/body field (prose, above), Jira's carry a title and a body that are
// budgeted apart (jiraProse, above), and a Bash call carries an opaque command string that only a
// gh-write invocation makes readable (ghWriteProse, above). Any other tool yields nothing to check.
func extractProse(tool string, raw json.RawMessage, cwd string) []proseField {
	switch {
	case tool == "Bash":
		var b bashInput
		if json.Unmarshal(raw, &b) != nil {
			return nil
		}
		t, k, bud, ok := ghWriteProse(b.Command, cwd)
		if !ok {
			return nil
		}
		return []proseField{{Text: t, Kind: k, Budget: bud}}
	case budgetgate.Vendor(tool) == "jira":
		var in jiraInput
		if json.Unmarshal(raw, &in) != nil {
			return nil
		}
		return jiraProse(tool, in)
	}
	text, budget, kind := prose(tool, raw)
	if text == "" {
		return nil
	}
	return []proseField{{Text: text, Kind: kind, Budget: budget}}
}

// The budget check, sibling forwarding, and their word-counting live in internal/budgetgate now
// — gh-write's own backstop needs the exact same gate, not a second copy of it. These names stay
// as thin aliases so the hook logic below and the tests that exercise it don't have to spell the
// package out at every call site.
const (
	defaultIssueBudget   = budgetgate.IssueBudget
	defaultCommentBudget = budgetgate.CommentBudget
	defaultSummaryBudget = budgetgate.SummaryBudget
)

func proseWords(s string) int { return budgetgate.ProseWords(s) }
func evaluate(text, kind string, budget int) (bool, string) {
	return budgetgate.Evaluate(text, kind, budget)
}
func judgeCope(rawStdin []byte) budgetgate.Judgment     { return budgetgate.JudgeCope(rawStdin) }
func judgeBasanite(rawStdin []byte) budgetgate.Judgment { return budgetgate.JudgeBasanite(rawStdin) }

// evaluateField resolves a field's budget and checks it. Resolution can't be one call for every
// kind: a summary carries its own override, deliberately not riding on TICKETVOICE_MAX_WORDS, and
// its denial reason is its own too — see budgetgate.EvaluateSummary.
func evaluateField(f proseField) (bool, string) {
	budget := budgetgate.BudgetForKind(f.Kind, f.Budget)
	if f.Kind == "summary" {
		return budgetgate.EvaluateSummary(f.Text, budget)
	}
	return evaluate(f.Text, f.Kind, budget)
}

// trackerIdentity pulls whatever pre-existing id an MCP tool_input already carries — Linear's "id"
// for an issue edit (save_issue) and "issueId" for a comment attached to one, Jira's "issueIdOrKey"
// on an edit, comment, or worklog — so attemptstate.Key can tell "the same ticket, retried" from
// "a different ticket that happens to trip the same rules." A fresh create on either tracker has
// none of these and returns "" — see ghWriteIdentity for the same boundary case on the Bash
// surface, and attemptstate.Key's doc comment for what an empty anchor means.
func trackerIdentity(raw json.RawMessage) string {
	var in struct {
		ID           string `json:"id"`
		IssueID      string `json:"issueId"`
		IssueIDOrKey string `json:"issueIdOrKey"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return ""
	}
	for _, id := range []string{in.ID, in.IssueID, in.IssueIDOrKey} {
		if id != "" {
			return id
		}
	}
	return ""
}

// ghWriteTargetID matches the numeric id gh-write's own CLI grammar puts after comment/edit — the
// issue or PR the call is already about, not one it's about to create.
var ghWriteTargetID = regexp.MustCompile(`\b(?:issue|pr|comment)\s+(?:comment|edit|review|reply)\s+(\d+)\b`)

// agentTagRune is budgetgate.AgentTag without its trailing space, for the already-tagged test. What
// follows the emoji is the writer's business — a space, a newline, nothing — and only the emoji
// itself says whether a body carries the tag.
const agentTagRune = "\U0001F916"

// ghWriteIdentity mirrors trackerIdentity for a Bash gh-write call. A create call has no target
// yet, so it returns "" the same way a fresh Linear or Jira issue does.
func ghWriteIdentity(command string) string {
	if m := ghWriteTargetID.FindStringSubmatch(command); m != nil {
		return m[1]
	}
	return ""
}

// bodyField is the field a message about the call as a whole should name. Extraction appends title
// before body, so on the two-field calls (a Jira create or edit) the body is last, and on every
// other call it is the only field there is.
func bodyField(fields []proseField) proseField { return fields[len(fields)-1] }

// siblingStdin is what the sibling scorers get. A Linear or Bash call is forwarded verbatim: the
// exact bytes this hook received, in the shape both siblings already read. A Jira call is in no
// shape either of them can read — `commentBody` is a field name neither has a case for, and
// `fields.description` is a level deeper than basanite's flat input struct reaches — so its body is
// bridged through the same LinearPayload gh-write uses to reach these two binaries.
//
// The summary is not forwarded. Linear's own title never is, and cope scores paragraph structure —
// length coefficient of variation, dangling ends — which a one-line title standing in for a
// paragraph would skew. Its 20-word budget is the control on it. A call carrying only a summary
// therefore has nothing to forward and returns nil, which skips both subprocesses rather than
// handing them an empty payload to guess at.
func siblingStdin(tool string, raw []byte, fields []proseField) (stdin []byte, bridgedKind string) {
	if budgetgate.Vendor(tool) != "jira" {
		return raw, ""
	}
	for _, f := range fields {
		if f.Kind != "summary" {
			return budgetgate.LinearPayload(f.Kind, f.Text), f.Kind
		}
	}
	return nil, ""
}

// tagPath names the tool_input field taggedInput should rewrite, as a path from the input object's
// root — one element for a top-level field, two for editJiraIssue, which nests every field it sets
// under `fields`. nil means there is nothing to tag: a Bash call (GitHub's tag is gh-write's own
// job, and "description"/"body" mean nothing on a command string), a Linear patch (a diff against
// an existing description, not a fresh post, so no single field owns the prefix), or a Jira summary.
//
// The summary never carries the tag. Four characters out of a 20-word budget is real, and a board
// or list view showing a truncated title is the worst place to spend them; the body is where a
// reader who has actually opened the ticket sees the provenance. A Jira edit that replaces a whole
// description does get tagged — that is a fresh post in a field, not a patch — and the
// already-tagged guard in taggedInput keeps a second edit from stacking a second marker.
func tagPath(tool, kind string) []string {
	m := budgetgate.Method(tool)
	switch {
	case budgetgate.Vendor(tool) == "linear":
		switch kind {
		case "issue description":
			return []string{"description"}
		case "comment", "diff comment", "diff review":
			return []string{"body"}
		}
	case m == "createJiraIssue":
		if kind == "issue description" {
			return []string{"description"}
		}
	case m == "editJiraIssue":
		if kind == "issue description" {
			return []string{"fields", "description"}
		}
	case m == "addCommentToJiraIssue", m == "addOrEditJiraIssueComment", m == "addWorklogToJiraIssue":
		return []string{"commentBody"}
	case m == "addOrEditJiraIssueWorklog":
		return []string{"comment"}
	}
	return nil
}

// tagField prepends the agent tag to one string field of obj, in place. Reports false and leaves
// obj alone when the key is absent, already tagged, or holds anything but a JSON string — an ADF
// document among them, since there is no correct place to put a prefix in a node tree.
func tagField(obj map[string]json.RawMessage, field string) bool {
	rawVal, ok := obj[field]
	if !ok {
		return false
	}
	var val string
	// Already-tagged is tested on the RUNE, not on AgentTag's "🤖 " with its trailing space. A body
	// that opens "🤖\n\nImpact: ..." — tag on its own line, which is what a writer does when the
	// impact leads — is tagged, and comparing against the spaced form read it as untagged and
	// prepended a second one. Observed live 2026-09-14: descriptions posted with "🤖 🤖".
	if json.Unmarshal(rawVal, &val) != nil || strings.HasPrefix(strings.TrimLeft(val, " \t"), agentTagRune) {
		return false
	}
	tagged, err := json.Marshal(budgetgate.AgentTag + val)
	if err != nil {
		return false
	}
	obj[field] = tagged
	return true
}

// taggedInput returns the original tool_input with the agent tag prepended to the one field that
// carries prose — as a full replacement object, since Claude Code's updatedInput replaces the whole
// input rather than merging, so every other field (id, teamId, cloudId, issueTypeName, whatever
// else the real schema carries that this hook never parses) has to round-trip untouched. Returns
// nil when there's nothing to tag (see tagPath), the tag is disabled, or the input can't be read
// back as a plain object.
//
// A two-element path is editJiraIssue's nested `fields` map, which round-trips the same way the
// outer object does: the sibling keys of the field being tagged are values this hook does not
// understand and must not drop.
func taggedInput(tool string, raw json.RawMessage, kind string) json.RawMessage {
	if !budgetgate.AgentTagEnabled() {
		return nil
	}
	path := tagPath(tool, kind)
	if len(path) == 0 {
		return nil
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return nil
	}
	// With contentFormat "adf" a string body is a serialized ADF document, and a prefix in front
	// of it would corrupt the JSON; there is no correct place to put a tag in the node tree.
	if strings.EqualFold(jsonString(obj["contentFormat"]), "adf") {
		return nil
	}

	switch len(path) {
	case 1:
		if !tagField(obj, path[0]) {
			return nil
		}
	case 2:
		var nested map[string]json.RawMessage
		if json.Unmarshal(obj[path[0]], &nested) != nil || !tagField(nested, path[1]) {
			return nil
		}
		reNested, err := json.Marshal(nested)
		if err != nil {
			return nil
		}
		obj[path[0]] = reNested
	default:
		return nil
	}

	out, err := json.Marshal(obj)
	if err != nil {
		return nil
	}
	return out
}

// retryNowLine replaces the old "Cut it and call again," which told the model what to do but not
// what to refrain from. The observed failure was Claude choosing to ask the operator to rewrite
// the ticket by hand instead of retrying itself, so the line has to name that choice, not just the
// fix.
const retryNowLine = "Revise it and call again now — asking the operator to do the rewrite is the failure this reason exists to prevent."

// deltaNote reports what changed in the violation set since the last denial of this same
// sequence, or "" on the first attempt (prev empty). Naming what's gone, what's still there, and
// what's new is what lets a rewrite be judged instead of repeated blind.
func deltaNote(prev, cur []string) string {
	if len(prev) == 0 {
		return ""
	}
	curSet := make(map[string]bool, len(cur))
	for _, id := range cur {
		curSet[id] = true
	}
	prevSet := make(map[string]bool, len(prev))
	var gone, stayed []string
	for _, id := range prev {
		prevSet[id] = true
		if curSet[id] {
			stayed = append(stayed, id)
		} else {
			gone = append(gone, id)
		}
	}
	var added []string
	for _, id := range cur {
		if !prevSet[id] {
			added = append(added, id)
		}
	}

	var parts []string
	if len(gone) > 0 {
		parts = append(parts, "cleared: "+strings.Join(gone, ", "))
	}
	if len(stayed) > 0 {
		parts = append(parts, "still flagged: "+strings.Join(stayed, ", "))
	}
	if len(added) > 0 {
		parts = append(parts, "newly flagged: "+strings.Join(added, ", "))
	}
	if len(parts) == 0 {
		return ""
	}
	return "Since the last attempt — " + strings.Join(parts, "; ") + "."
}

// stalledNote is the additionalContext a stalled sequence gets instead of a fourth denial — see
// runHookWithInput's escalation branch. It still names what's flagged, so letting the write
// through isn't the same as staying silent about it. citations never reaches here — it's exempt
// from escalation (see the escalation guard) — so it isn't a parameter.
func stalledNote(kind string, attempt int, cope, basanite, impact budgetgate.Judgment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "This %s went through on attempt %d with the same hit(s) still flagged. A deny that "+
		"never shrinks is a loop, not a gate.", kind, attempt)
	if cope.Flagged {
		fmt.Fprintf(&b, "\n\ncope still flags this:\n\n%s", cope.Note)
	}
	if basanite.Flagged {
		fmt.Fprintf(&b, "\n\nbasanite still flags this:\n\n%s", basanite.Note)
	}
	if impact.Flagged {
		fmt.Fprintf(&b, "\n\n%s", impact.Note)
	}
	return b.String()
}

// runHookWithInput is the hook's decision logic, taking the raw bytes so the same bytes can be
// forwarded to the siblings unmodified and so this runs without a subprocess in tests. Returns nil
// when the call should proceed with no hook involvement at all — untagged, since there was nothing
// to tag (a Bash call, a patch, or the tag disabled) as well as unflagged.
//
// Being over budget always denies, attempt count or not — it's the one check meant to be a hard
// limit, not a register a rewrite can talk its way past (see CHANGELOG.md). cope and basanite are
// the opposite case: a flagged-but-in-budget write tracks its own retry sequence in
// internal/attemptstate, keyed on session, tool, and kind, and on the third attempt in a row whose
// violation set hasn't shrunk since the one before it, this lets the write through with a note
// instead of denying a fourth time — a deny that never shrinks is a loop, not a gate. See
// stalledNote/deltaNote above for what the model actually sees at each step.
func runHookWithInput(raw []byte) *hookOutput {
	var in hookInput
	// A hook that cannot parse its input must not block the call it was watching.
	if json.Unmarshal(raw, &in) != nil {
		return nil
	}
	if name, ok := strictTool(in.ToolName); ok {
		return runStrict(in, strictTools[name])
	}
	in.ToolName = canonicalTool(in.ToolName)
	outerInput := in.ToolInput
	var wrapped bool
	in.ToolName, in.ToolInput, wrapped = unwrapExecuteWrite(in.ToolName, in.ToolInput)
	if out := denyRawGhWrite(in); out != nil {
		return out
	}
	fields := extractProse(in.ToolName, in.ToolInput, in.Cwd)
	if len(fields) == 0 {
		return nil
	}

	// Every field is checked before anything is reported, so a Jira create over on both its title
	// and its body is denied once carrying both counts. Reporting the first and stopping would make
	// Claude find the second on the retry, at the cost of a whole extra round trip.
	// Shape advice comes from the field that is actually over, not from the call: a create whose
	// title is too long and whose body is fine has nothing to say about body structure. Advice for
	// the comment and summary classes is empty by design (template.go), so a denied comment carries
	// the count and stops there.
	var overReasons []string
	var advice, adviceNote string
	for _, f := range fields {
		over, reason := evaluateField(f)
		if !over {
			continue
		}
		overReasons = append(overReasons, reason)
		if advice == "" {
			advice, adviceNote = budgetgate.Advice(in.ToolName, f.Subtype, f.Kind, f.Labels...)
		}
	}
	over := len(overReasons) > 0

	// The body is the field the whole-call checks below read: citations are cited in the body, the
	// impact line lives in the body, and the retry sequence is keyed on the body's kind. A summary
	// is never any of those things (see siblingStdin for the same boundary on the sibling forward).
	body := bodyField(fields)

	linear, _ := linearclient.New(in.Cwd) // nil, ok=false when no token is found anywhere — every
	// caller below already treats a nil client as "skip this check," the same fail-open posture a
	// missing cope-gate/basanite binary gets.
	// A Jira key (ABC-123) is not a Linear ticket, but it can share a Linear team's prefix, so the
	// Linear lookup would deny a real Jira reference as missing and call api.linear.app on every
	// Jira write. A nil client skips the ticket-id check; file:line and SHA checks still run.
	if budgetgate.Vendor(in.ToolName) == "jira" {
		linear = nil
	}

	// cope, basanite, and citecheck each make their own external call (a subprocess, a subprocess,
	// and up to a few HTTP/git calls respectively) and used to run one after another — this is the
	// hook's first concurrency, so none of that time simply adds up. Each already bounds itself
	// internally (judgeSibling's 3s context, linearclient's 4s context, citecheck's own git
	// timeouts), so wg.Wait() here is already bounded by the slowest of those, not unbounded — an
	// additional outer timeout would either never fire or, if it somehow did, read cope/basanite/
	// citations/citeIDs while a goroutine was still writing them, which is a real data race for no
	// real benefit given every leaf already has its own ceiling.
	//
	// A nil sibling stdin (a Jira call carrying only a summary) skips both subprocesses rather than
	// handing them an empty payload to guess at; the citation check still runs on the body.
	var cope, basanite, citations budgetgate.Judgment
	var citeIDs []string
	var wg sync.WaitGroup
	sib, bridged := siblingStdin(in.ToolName, raw, fields)
	if sib != nil {
		wg.Add(2)
		go func() { defer wg.Done(); cope = judgeCope(sib) }()
		go func() { defer wg.Done(); basanite = judgeBasanite(sib) }()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		citations, citeIDs = citecheck.Judge(context.Background(), linear, in.Cwd, body.Text)
	}()
	wg.Wait()

	// A bridged payload makes both siblings name Linear — the tool cope was handed, the label
	// basanite derives from a missing file_path. Correcting it here is the only place that can:
	// the payload has to keep the Linear shape or cope returns no verdict at all.
	if bridged != "" {
		cope.Note = budgetgate.Relabel(cope.Note, in.ToolName, bridged)
		basanite.Note = budgetgate.Relabel(basanite.Note, in.ToolName, bridged)
	}

	// impactline only applies to the ticket's own description, not a comment on it, and needs no
	// network call — it runs synchronously, outside the goroutine group above.
	var impact budgetgate.Judgment
	if body.Kind == "issue description" {
		impact = impactline.Judge(body.Text)
	}

	// Only one kind per call maps to a taggable field (tagPath returns nil for a summary), so the
	// first non-nil result is the only one there is.
	var updatedInput json.RawMessage
	for _, f := range fields {
		if u := taggedInput(in.ToolName, in.ToolInput, f.Kind); u != nil {
			updatedInput = u
			break
		}
	}
	if wrapped && updatedInput != nil {
		updatedInput = rewrapExecuteWrite(outerInput, updatedInput)
	}

	var identity string
	if in.ToolName == "Bash" {
		var b bashInput
		if json.Unmarshal(in.ToolInput, &b) == nil {
			identity = ghWriteIdentity(b.Command)
		}
	} else {
		identity = trackerIdentity(in.ToolInput)
	}
	key := attemptstate.Key{SessionID: in.SessionID, Tool: in.ToolName, Kind: body.Kind, Anchor: identity}

	if !over && !cope.Flagged && !basanite.Flagged && !impact.Flagged && !citations.Flagged {
		attemptstate.Clear(key)
		if updatedInput == nil {
			return nil
		}
		var out hookOutput
		out.HookSpecificOutput.HookEventName = "PreToolUse"
		out.HookSpecificOutput.PermissionDecision = "allow"
		out.HookSpecificOutput.UpdatedInput = updatedInput
		return &out
	}

	var impactIDs []string
	if impact.Flagged {
		impactIDs = []string{impactline.ViolationID}
	}
	curIDs := budgetgate.AllViolationIDs(
		budgetgate.ViolationIDs("cope", cope.Note),
		budgetgate.ViolationIDs("basanite", basanite.Note),
		impactIDs,
		citeIDs,
	)
	rec := attemptstate.Load(key)
	attempt := rec.Attempts + 1

	// citations is exempt from escalation: a nonexistent ticket, file, or SHA doesn't become real
	// by attempt 3, so it always denies regardless of attempt count, the same as being over budget.
	if !over && !citations.Flagged && attempt >= 3 && len(curIDs) >= len(rec.Prior) {
		attemptstate.Clear(key)
		var out hookOutput
		out.HookSpecificOutput.HookEventName = "PreToolUse"
		out.HookSpecificOutput.PermissionDecision = "allow"
		out.HookSpecificOutput.AdditionalContext = stalledNote(body.Kind, attempt, cope, basanite, impact)
		out.HookSpecificOutput.UpdatedInput = updatedInput
		return &out
	}

	var reason string
	if over {
		reason = strings.Join(overReasons, "\n\n")
	} else {
		// The number quoted here has to be the one actually in force for this class, or a
		// within-budget denial names a cap the write was never measured against.
		bf := bodyField(fields)
		reason = fmt.Sprintf("This %s is inside the %d-word budget, but a sibling scorer flagged it on the way out.",
			bf.Kind, budgetgate.BudgetForKind(bf.Kind, bf.Budget))
	}
	if cope.Flagged {
		reason += fmt.Sprintf("\n\ncope flagged this:\n\n%s", cope.Note)
	}
	if basanite.Flagged {
		reason += fmt.Sprintf("\n\nbasanite flagged this:\n\n%s", basanite.Note)
	}
	if impact.Flagged {
		reason += "\n\n" + impact.Note
	}
	if citations.Flagged {
		reason += "\n\n" + citations.Note
	}
	for _, extra := range []string{advice, adviceNote} {
		if extra != "" {
			reason += "\n\n" + extra
		}
	}
	if delta := deltaNote(rec.Prior, curIDs); delta != "" {
		reason += "\n\n" + delta
	}
	reason += "\n\n" + retryNowLine

	attemptstate.Save(key, attemptstate.Record{Attempts: attempt, Prior: curIDs,
		Label: pendingLabel(body.Kind, identity, in.ToolName), Reason: clip(reason, 600)})

	var out hookOutput
	out.HookSpecificOutput.HookEventName = "PreToolUse"
	out.HookSpecificOutput.PermissionDecision = "deny"
	out.HookSpecificOutput.PermissionDecisionReason = reason
	return &out
}

// denyRawGhWrite refuses a raw gh write whose body sits in a flag ticketvoice can't read, and names
// the gh-write command that carries the same body where it can. There is no body to judge and a
// compliant path always exists, so this never touches attemptstate and never softens. When gh-write
// isn't installed there is no compliant path, and it fails open like a missing cope-gate.
func denyRawGhWrite(in hookInput) *hookOutput {
	if in.ToolName != "Bash" {
		return nil
	}
	var b bashInput
	if json.Unmarshal(in.ToolInput, &b) != nil {
		return nil
	}
	w, ok := ghcmd.RawWrite(b.Command)
	if !ok {
		return nil
	}
	if _, err := exec.LookPath("gh-write"); err != nil {
		return nil
	}
	var out hookOutput
	out.HookSpecificOutput.HookEventName = "PreToolUse"
	out.HookSpecificOutput.PermissionDecision = "deny"
	out.HookSpecificOutput.PermissionDecisionReason = rawGhDenyReason(w)
	return &out
}

// rawGhDenyReason names the gh-write command that replaces w, with the --body-file form first when
// the body is already in a file. --body-file rather than `< path`: a redirect stops Claude Code's
// sandbox exclusion matching gh-write, and the sandboxed call can't reach api.github.com.
func rawGhDenyReason(w ghcmd.Write) string {
	var head, cmd string
	switch {
	case w.Object == "api" && w.Target != "":
		head = "This `gh api` call edits a comment's body in a -f/-F field, which ticketvoice can't score."
		cmd = "gh-write comment edit " + w.Target + " --repo <owner>/<repo>"
	case w.Object == "api":
		return "This `gh api` call sends a body in a -f/-F field, which ticketvoice can't score, and gh-write has no form for it. " +
			"Post a new issue or PR comment with `gh-write <issue|pr> comment <number>` and the body on stdin instead. " +
			"To answer a PR review comment in its thread, use `gh-write pr reply <pr> <comment-id>`."
	default:
		head = fmt.Sprintf("This `gh %s %s` carries its body in a flag, which ticketvoice can't score.", w.Object, w.Verb)
		parts := []string{"gh-write", w.Object, w.Verb}
		if w.Target != "" {
			parts = append(parts, w.Target)
		}
		cmd = strings.Join(append(parts, w.Passthrough...), " ")
	}
	file := w.BodyFile
	if file == "" || file == "-" {
		file = w.Redirect
	}
	reason := head + " Use gh-write, which reads the body from --body-file or stdin and runs the same budget and cope/basanite checks:\n\n"
	if file != "" {
		reason += "  " + cmd + " --body-file " + file + "\n\nor with the text inline:\n\n"
	}
	reason += "  " + cmd + " <<'EOF'\n  ...\n  EOF\n\nMake that call now — asking the operator to post it by hand is the failure this reason exists to prevent."
	return reason
}

func runHook() {
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		return
	}
	out := runHookWithInput(raw)
	if out == nil {
		return
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
}

// runCheck runs prose through the same gate as the hook, outside a tool call — for gating this
// project's own docs the way cope gates README.md through cope-gate and effigy writes its README
// through its own Layer 2. ticketvoice doesn't generate prose, so the analogue is narrower: check a
// slice of prose against the same budget a Linear write would face, as if it were a ticket entry.
func runCheck(args []string) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	field := fs.String("field", "issue", `budget to check against: "issue", "comment" or "release-note"`)
	asJSON := fs.Bool("json", false, `with -field release-note, print {"flags": [...], "notRun": [...]}`)
	// Go's flag package stops at the first positional argument, so the file may come before or after
	// the flags.
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		file := fs.Arg(0)
		if err := fs.Parse(fs.Args()[1:]); err != nil {
			return 2
		}
		if fs.NArg() != 0 {
			fmt.Fprintln(os.Stderr, "usage: ticketvoice --check <file|-> [-field issue|comment|release-note] [-json]")
			return 2
		}
		_ = fs.Parse([]string{file})
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: ticketvoice --check <file|-> [-field issue|comment|release-note] [-json]")
		return 2
	}
	if *field == "release-note" {
		return runReleaseNoteCheck(fs.Arg(0), *asJSON)
	}

	kind, budget := "issue description", defaultIssueBudget
	if *field == "comment" {
		kind, budget = "comment", defaultCommentBudget
	}
	budget = budgetgate.BudgetForKind(kind, budget)

	path := fs.Arg(0)
	var data []byte
	var err error
	if path == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}

	over, reason := evaluate(string(data), kind, budget)
	if !over {
		fmt.Printf("%s: %d words against a %d-word %s budget — within budget.\n", path, proseWords(string(data)), budget, kind)
		return 0
	}
	if advice, _ := budgetgate.Advice("", "", kind); advice != "" {
		reason += "\n\n" + advice
	}
	fmt.Println(reason + "\n\nCut it and check again.")
	return 1
}

// runReleaseNoteCheck checks a release note per entry and through cope and basanite (package
// releasenote). Exit 0 when nothing is flagged, 1 when something is, 2 when the file can't be read.
// A scorer that could not run is reported but does not by itself fail the check: basanite needs a
// locally built report and never runs in CI.
func runReleaseNoteCheck(path string, asJSON bool) int {
	if path == "-" {
		f, err := os.CreateTemp("", "ticketvoice-stdin-*.md")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		defer os.Remove(f.Name())
		_, err = io.Copy(f, os.Stdin)
		f.Close()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		path = f.Name()
	}
	res, err := releasenote.Check(path, releasenote.ExecRunner)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if asJSON {
		_ = json.NewEncoder(os.Stdout).Encode(res)
	} else {
		for _, f := range res.Flags {
			fmt.Println(f)
		}
		for _, n := range res.NotRun {
			fmt.Println("not run: " + n)
		}
		if len(res.Flags) == 0 {
			fmt.Printf("%s: no release-note flags.\n", path)
		}
	}
	if len(res.Flags) > 0 {
		return 1
	}
	return 0
}

// pendingLabel names a denied write for the Stop hook's list, e.g. "comment on CUR-12 (save_comment)".
func pendingLabel(kind, anchor, tool string) string {
	if anchor == "" {
		anchor = "a new item"
	}
	if i := strings.LastIndex(tool, "__"); i >= 0 {
		tool = tool[i+2:]
	}
	return fmt.Sprintf("%s on %s (%s)", kind, anchor, tool)
}

// clip shortens s to at most n runes, marking the cut.
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--version", "-version":
			fmt.Println(buildVersion())
			return
		case "--check":
			os.Exit(runCheck(os.Args[2:]))
		case "stop":
			os.Exit(runStop(os.Stdin, os.Stdout))
		case "prompt":
			os.Exit(runPrompt(os.Stdin, os.Stdout))
		case "drop":
			os.Exit(runDrop(os.Args[2:], os.Stdout))
		}
	}
	runHook()
}
