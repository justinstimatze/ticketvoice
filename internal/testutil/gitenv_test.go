package testutil

import (
	"io/fs"
	"os"
	"os/exec"
	"path"
	"strings"
	"testing"
)

// The variables are gone before any test runs, so the test needs a second
// process that starts with them set.
func TestImportDropsGitEnv(t *testing.T) {
	const child = "TESTUTIL_GIT_ENV_CHILD"
	if os.Getenv(child) != "" {
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, "GIT_") {
				t.Errorf("still set: %s", kv)
			}
		}
		return
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestImportDropsGitEnv$")
	cmd.Env = append(os.Environ(), child+"=1", "GIT_DIR=/decoy", "GIT_INDEX_FILE=/decoy/index")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

// A package reaches git when its source names the program, or imports a
// package here that does. If it has tests, one of them must import this one.
func TestEveryPackageThatReachesGitImportsThis(t *testing.T) {
	root := os.DirFS("../..")
	code, tests := map[string]string{}, map[string]string{} // directory to source
	err := fs.WalkDir(root, ".", func(file string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && file != "." && strings.HasPrefix(d.Name(), "."),
			d.IsDir() && d.Name() == "testutil":
			return fs.SkipDir
		case d.IsDir() || path.Ext(file) != ".go":
			return nil
		}
		body, err := fs.ReadFile(root, file)
		if strings.HasSuffix(file, "_test.go") {
			tests[path.Dir(file)] += string(body)
		} else {
			code[path.Dir(file)] += string(body)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	const module = "github.com/justinstimatze/ticketvoice/"
	viaGit := map[string]bool{}
	reaches := func(src string) bool {
		for dir := range viaGit {
			if strings.Contains(src, `"`+module+dir+`"`) {
				return true
			}
		}
		return strings.Contains(src, `"git"`)
	}
	for n := -1; n != len(viaGit); {
		n = len(viaGit)
		for dir, src := range code {
			if reaches(src) {
				viaGit[dir] = true
			}
		}
	}
	for dir, src := range tests {
		if reaches(code[dir]+src) && !strings.Contains(src, `_ "`+module+`internal/testutil"`) {
			t.Errorf("%s: tests can reach git, so one must import _ %q", dir, module+"internal/testutil")
		}
	}
}
