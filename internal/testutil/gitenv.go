// Package testutil keeps tests that run git inside their own temp repos.
// Import it for effect from any package whose tests reach git:
//
//	import _ "github.com/justinstimatze/ticketvoice/internal/testutil"
package testutil

import (
	"os"
	"strings"
)

// init unsets every GIT_* variable in the test process. A git hook exports
// GIT_INDEX_FILE, and GIT_DIR too in a linked worktree; a test that runs git
// in a temp repo would inherit them and act on the repo being committed to.
func init() {
	for _, kv := range os.Environ() {
		if k, _, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(k, "GIT_") {
			_ = os.Unsetenv(k)
		}
	}
}
