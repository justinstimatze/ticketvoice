package citecheck

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/justinstimatze/ticketvoice/internal/linearclient"
	_ "github.com/justinstimatze/ticketvoice/internal/testutil" // clears GIT_*
)

// fakeLinear serves TeamKeys from a fixed set and Exists from a real/missing set, mirroring the
// verified live response shapes.
func fakeLinear(t *testing.T, teamKeys []string, realIDs []string) *linearclient.Client {
	t.Helper()
	real := map[string]bool{}
	for _, id := range realIDs {
		real[id] = true
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		switch {
		case strings.Contains(body.Query, "teams"):
			nodes := make([]map[string]string, len(teamKeys))
			for i, k := range teamKeys {
				nodes[i] = map[string]string{"key": k}
			}
			json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"teams": map[string]any{"nodes": nodes}},
			})
		case strings.Contains(body.Query, "issue"):
			id, _ := body.Variables["id"].(string)
			if real[id] {
				json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"issue": map[string]any{"id": "uuid-" + id}}})
			} else {
				json.NewEncoder(w).Encode(map[string]any{
					"data": nil,
					"errors": []map[string]any{{
						"message":    "Entity not found: Issue",
						"extensions": map[string]any{"code": "INPUT_ERROR"},
					}},
				})
			}
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("TICKETVOICE_STATE_DIR", t.TempDir())
	return &linearclient.Client{Token: "lin_api_test", Endpoint: srv.URL, HTTP: srv.Client()}
}

func TestJudgeTicketIDsIgnoresJargonNotMatchingATeamKey(t *testing.T) {
	client := fakeLinear(t, []string{"ABC", "ENG"}, nil)
	text := "Fixed the UTF-8 decoding bug, updated to GPT-4, matches RFC-2119, unrelated to COVID-19 or SHA-256."
	j, ids := Judge(context.Background(), client, "", text)
	if j.Flagged {
		t.Fatalf("jargon matching the ticket-id shape must never reach Linear, got flagged: %s (ids=%v)", j.Note, ids)
	}
}

func TestJudgeTicketIDsFlagsConfirmedNonexistent(t *testing.T) {
	client := fakeLinear(t, []string{"ABC"}, []string{"ABC-1"})
	j, ids := Judge(context.Background(), client, "", "See ABC-1 for context, and ABC-999 which doesn't exist.")
	if !j.Flagged || !strings.Contains(j.Note, "ABC-999") {
		t.Fatalf("want flagged naming ABC-999, got %+v ids=%v", j, ids)
	}
	if strings.Contains(j.Note, "ABC-1 ") || strings.Contains(j.Note, "ABC-1,") {
		t.Fatalf("a real ticket id must not be flagged: %s", j.Note)
	}
}

func TestJudgeTicketIDsCleanWhenAllReal(t *testing.T) {
	client := fakeLinear(t, []string{"ABC"}, []string{"ABC-1", "ABC-2"})
	j, _ := Judge(context.Background(), client, "", "ABC-1 and ABC-2 are both real.")
	if j.Flagged {
		t.Fatalf("want clean when every cited id exists, got %s", j.Note)
	}
}

func TestJudgeSkipsTicketIDsWithNoClient(t *testing.T) {
	j, ids := Judge(context.Background(), nil, "", "ABC-999999 would fail if checked.")
	if j.Flagged || ids != nil {
		t.Fatalf("with no Linear client, ticket-id checking must fully skip, got %+v ids=%v", j, ids)
	}
}

func TestJudgeFileLineFlagsMissingFile(t *testing.T) {
	dir := t.TempDir()
	text := "See `nope.go:10` for the bug."
	j, ids := Judge(context.Background(), nil, dir, text)
	if !j.Flagged || !strings.Contains(j.Note, "nope.go") {
		t.Fatalf("want flagged naming the missing file, got %+v", j)
	}
	if len(ids) != 1 || ids[0] != "cite:file:nope.go" {
		t.Fatalf("want one file citation id, got %v", ids)
	}
}

func TestJudgeFileLineFlagsLineOutOfRange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "real.go")
	if err := os.WriteFile(path, []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	j, _ := Judge(context.Background(), nil, dir, "See `real.go:99` for the bug.")
	if !j.Flagged || !strings.Contains(j.Note, "3 lines") {
		t.Fatalf("want flagged naming the real line count, got %+v", j)
	}
}

func TestJudgeFileLineCleanWithinRange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "real.go")
	if err := os.WriteFile(path, []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	j, _ := Judge(context.Background(), nil, dir, "See `real.go:2` and `real.go:1-3` for the bug.")
	if j.Flagged {
		t.Fatalf("want clean for lines within range, got %s", j.Note)
	}
}

func TestJudgeFileLineSkipsRelativePathWithNoCwd(t *testing.T) {
	j, _ := Judge(context.Background(), nil, "", "See `some/file.go:10`.")
	if j.Flagged {
		t.Fatalf("a relative path with no cwd can't be resolved and must fail open, got %s", j.Note)
	}
}

// setupGitRepoWithFile creates a git repo with one file at a nested path and commits it, so
// trackedFiles (git ls-files) has something real to search.
func setupGitRepoWithFile(t *testing.T, relPath, content string) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	full := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	run("init", "-q")
	run("add", relPath)
	run("commit", "-q", "-m", "init")
	return dir
}

// Real case from a 2026-09-05 audit of live ticket bodies: CUR-886 cited `auth.ts:294-303` where
// the real file is web/src/lib/chat/server/auth.ts — a bare basename shorthand, not a broken
// reference. The literal-path check alone flagged this as missing; the basename fallback fixes it.
func TestJudgeFileLineResolvesBareBasename(t *testing.T) {
	dir := setupGitRepoWithFile(t, "web/src/lib/chat/server/auth.ts", "line1\nline2\nline3\n")
	j, _ := Judge(context.Background(), nil, dir, "See `auth.ts:2` for the bug.")
	if j.Flagged {
		t.Fatalf("a bare basename matching exactly one tracked file must resolve clean, got %s", j.Note)
	}
}

func TestJudgeFileLineBareBasenameStillCatchesOutOfRangeLine(t *testing.T) {
	dir := setupGitRepoWithFile(t, "web/src/lib/chat/server/auth.ts", "line1\nline2\nline3\n")
	j, _ := Judge(context.Background(), nil, dir, "See `auth.ts:99` for the bug.")
	if !j.Flagged || !strings.Contains(j.Note, "3 lines") {
		t.Fatalf("basename resolution must still check the real line count, got %+v", j)
	}
}

func TestJudgeFileLineAmbiguousBasenameFailsOpen(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	for _, rel := range []string{"a/auth.ts", "b/auth.ts"} {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q")
	run("add", "a/auth.ts", "b/auth.ts")
	run("commit", "-q", "-m", "init")

	j, _ := Judge(context.Background(), nil, dir, "See `auth.ts:1` for the bug.")
	if j.Flagged {
		t.Fatalf("two tracked files sharing a basename must fail open rather than guess, got %s", j.Note)
	}
}

// git behavior confirmed by direct test before writing this: both "not a repo" and "SHA doesn't
// exist" exit `git cat-file -e <sha>^{commit}` at code 128 — indistinguishable without first
// confirming cwd is actually a repo.
func setupGitRepo(t *testing.T) (dir, realSHA string) {
	t.Helper()
	dir = t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "f.txt")
	run("commit", "-q", "-m", "init")
	return dir, run("rev-parse", "HEAD")
}

func TestJudgeSHACleanForRealCommit(t *testing.T) {
	dir, sha := setupGitRepo(t)
	j, _ := Judge(context.Background(), nil, dir, "Fixed in `"+sha[:12]+"`.")
	if j.Flagged {
		t.Fatalf("want clean for a real commit, got %s", j.Note)
	}
}

func TestJudgeSHAFlagsNonexistentCommitInARealRepo(t *testing.T) {
	dir, _ := setupGitRepo(t)
	j, ids := Judge(context.Background(), nil, dir, "Fixed in `deadbeef1234`.")
	if !j.Flagged || !strings.Contains(j.Note, "deadbeef1234") {
		t.Fatalf("want flagged naming the bogus SHA, got %+v", j)
	}
	if len(ids) != 1 || ids[0] != "cite:sha:deadbeef1234" {
		t.Fatalf("want one sha citation id, got %v", ids)
	}
}

func TestJudgeSHASkipsWhenNotAGitRepo(t *testing.T) {
	dir := t.TempDir() // not a git repo
	j, _ := Judge(context.Background(), nil, dir, "Fixed in `deadbeef1234`.")
	if j.Flagged {
		t.Fatalf("outside a git repo, a SHA-shaped citation must fail open, got %s", j.Note)
	}
}

func TestJudgeSHASkipsWithNoCwd(t *testing.T) {
	j, _ := Judge(context.Background(), nil, "", "Fixed in `deadbeef1234`.")
	if j.Flagged {
		t.Fatalf("with no cwd, SHA checking must skip entirely, got %s", j.Note)
	}
}

// Real case from a 2026-09-05 audit of live ticket bodies: CUR-855 cited three 24-hex-character
// conversation ids (Mongo-ObjectId-shaped, not git SHAs) that happened to match the old 7-40 hex
// range and got misreported as nonexistent commits.
func TestJudgeSHAIgnoresImplausibleLengthHexIDs(t *testing.T) {
	dir, _ := setupGitRepo(t)
	j, ids := Judge(context.Background(), nil, dir, "Seen in `6a984bfbf207350b3e3a5fe9`, English.")
	if j.Flagged || ids != nil {
		t.Fatalf("a 24-hex-char id outside the plausible SHA-length range must never be checked, got %+v ids=%v", j, ids)
	}
}

func TestJudgeSHAStillFlagsFullLengthBogusSHA(t *testing.T) {
	dir, _ := setupGitRepo(t)
	j, ids := Judge(context.Background(), nil, dir, "Fixed in `"+strings.Repeat("d", 40)+"`.")
	if !j.Flagged || len(ids) != 1 {
		t.Fatalf("a full 40-char bogus SHA must still be checked and flagged, got %+v ids=%v", j, ids)
	}
}

func TestJudgeCleanWhenNothingCited(t *testing.T) {
	j, ids := Judge(context.Background(), nil, "", "Just an ordinary sentence with no citations at all.")
	if j.Flagged || ids != nil {
		t.Fatalf("want fully clean, got %+v ids=%v", j, ids)
	}
}

func TestJudgeSHAMissingSuggestsFetch(t *testing.T) {
	dir, realSHA := setupGitRepo(t)
	j, ids := Judge(context.Background(), nil, dir, "Merged as `"+strings.Repeat("d", 40)+"` and `"+strings.Repeat("e", 40)+"`.")
	if !j.Flagged || len(ids) != 2 {
		t.Fatalf("want both bogus SHAs flagged, got %+v ids=%v", j, ids)
	}
	if n := strings.Count(j.Note, "git fetch origin"); n != 1 {
		t.Fatalf("want the fetch hint exactly once, got %d in:\n%s", n, j.Note)
	}
	if j, _ := Judge(context.Background(), nil, dir, "Merged as `"+realSHA+"`."); strings.Contains(j.Note, "git fetch") {
		t.Fatalf("no fetch hint when every SHA exists, got %q", j.Note)
	}
}

// Real case, 2026-10-07: the mayor checkout sat on a stale branch, and a comment citing
// web/e2e/scenarios/two-tabs-one-conversation.spec.ts, merged to origin/develop that evening, was
// flagged as nonexistent. A path on a remote branch is real even when this checkout lacks it.
func TestJudgeFileLineCleanWhenOnlyOnARemoteBranch(t *testing.T) {
	dir := setupGitRepoWithFile(t, "README.md", "x\n")
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	base := run("rev-parse", "HEAD")
	run("checkout", "-q", "-b", "feature")
	full := filepath.Join(dir, "web/e2e/new.spec.ts")
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte("a\nb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "web/e2e/new.spec.ts")
	run("commit", "-q", "-m", "add spec")
	run("update-ref", "refs/remotes/origin/develop", run("rev-parse", "HEAD"))
	run("checkout", "-q", base)

	j, _ := Judge(context.Background(), nil, dir, "See `web/e2e/new.spec.ts:2`.")
	if j.Flagged {
		t.Fatalf("a path present on origin/develop must not be called nonexistent, got %s", j.Note)
	}
	j, _ = Judge(context.Background(), nil, dir, "See `web/e2e/new.spec.ts:90`.")
	if !j.Flagged || !strings.Contains(j.Note, "2 lines") {
		t.Fatalf("a branch-only file must still have its line number checked, got %+v", j)
	}
	j, _ = Judge(context.Background(), nil, dir, "See `web/e2e/made-up.spec.ts:2`.")
	if !j.Flagged || !strings.Contains(j.Note, "doesn't exist") {
		t.Fatalf("a path on no branch must still be flagged, got %+v", j)
	}
}
