package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
)

// The freshness half of the Stop hook. A ticket named in a reply was too often described from a
// compaction summary or an earlier read rather than from the ticket: a parked ticket reported red,
// three finished ones reported as open work (jupiter, 2026-10-06). A rule to re-read before citing
// was already written down and was not followed, so this check reads the transcript instead: every
// ticket id the agent wrote this turn must have been fully read since the newest compaction, or the
// turn can't end. A list or search result doesn't count, since a title and a state are exactly
// what went stale.

// freshKeys are the Linear team keys whose ids the check looks for. TICKETVOICE_FRESH_KEYS
// overrides it with a comma-separated list; an empty value turns the check off.
func freshKeys() []string {
	v, set := os.LookupEnv("TICKETVOICE_FRESH_KEYS")
	if !set {
		return []string{"CUR"}
	}
	var keys []string
	for _, k := range strings.Split(v, ",") {
		if k = strings.TrimSpace(k); k != "" {
			keys = append(keys, regexp.QuoteMeta(k))
		}
	}
	return keys
}

// fullReadTools return a whole ticket. A tool not listed here (list_issues, search) proves only
// that a title went past.
var fullReadTools = map[string]string{
	"mcp__linear-strict__get_issue":         "issue",
	"mcp__linear-official__get_issue":       "id",
	"mcp__linear-full__linear_getIssueById": "id",
	// tafereel takes a Linear id as the name of the task imported from it. brief and log print the
	// task; claim, release and verify change its state and answer with it. evidence and comment
	// answer with nothing about the task, so they don't count.
	"mcp__tafereel__tafereel_brief":   "task",
	"mcp__tafereel__tafereel_log":     "task",
	"mcp__tafereel__tafereel_claim":   "task",
	"mcp__tafereel__tafereel_release": "task",
	"mcp__tafereel__tafereel_verify":  "task",
}

// tafereelReadRe matches the same reads made with the tafereel command line.
var tafereelReadRe = regexp.MustCompile(`\btafereel\s+(?:brief|log|claim|release|verify)\b[^;&|\n]*`)

// createTools return the ticket they made, so an id first seen in their result counts as read.
var createTools = map[string]bool{
	"mcp__linear-strict__create_issue": true,
}

// The Atlassian MCP's server name depends on how it was added (`atlassian`,
// `claude_ai_Atlassian_Rovo`), so Jira tools are matched on the method after the last `__`, the
// same way main.go matches the Jira write tools. searchJiraIssuesUsingJql is left out for the same
// reason list_issues is: a search result is a title and a status, which is what goes stale.

// fullReadField names the input field holding the ticket id when tool reads a whole ticket.
func fullReadField(tool string) (string, bool) {
	if field, ok := fullReadTools[tool]; ok {
		return field, true
	}
	if strings.HasSuffix(tool, "__getJiraIssue") {
		return "issueIdOrKey", true
	}
	return "", false
}

func isCreateTool(tool string) bool {
	return createTools[tool] || strings.HasSuffix(tool, "__createJiraIssue")
}

type transcriptEntry struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	IsMeta  bool   `json:"isMeta"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type contentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Name      string          `json:"name"`
	ID        string          `json:"id"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
}

func blocksOf(raw json.RawMessage) ([]contentBlock, string) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return nil, s
	}
	var bs []contentBlock
	_ = json.Unmarshal(raw, &bs)
	return bs, ""
}

// A long session's transcript runs to gigabytes, and reading it from the start took longer than the
// hook's 5 s timeout. The entries since the newest compaction sit at the end of the file, so they
// are read from there: a window of tailStart bytes, quadrupled until it holds a compaction boundary,
// and never past tailMax. A window that stops short of any boundary yields what it holds.
const (
	tailStart = 4 << 20
	tailMax   = 256 << 20
)

// entriesSinceCompaction decodes the transcript's user and assistant lines after the newest
// compaction boundary. ok is false when the file can't be opened.
func entriesSinceCompaction(transcriptPath string) ([]transcriptEntry, bool) {
	return entriesSinceCompactionWindow(transcriptPath, tailStart, tailMax)
}

func entriesSinceCompactionWindow(transcriptPath string, window, max int64) ([]transcriptEntry, bool) {
	f, err := os.Open(transcriptPath)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, false
	}
	for {
		lines, whole, err := readTail(f, fi.Size(), window)
		if err != nil {
			return nil, false
		}
		boundary := -1
		for i := len(lines) - 1; i >= 0; i-- {
			if isCompactBoundary(lines[i]) {
				boundary = i
				break
			}
		}
		if boundary < 0 && !whole && window < max {
			window *= 4
			continue
		}
		var entries []transcriptEntry
		for _, line := range lines[boundary+1:] {
			if !bytes.Contains(line, []byte(`"type":"user"`)) && !bytes.Contains(line, []byte(`"type":"assistant"`)) {
				continue
			}
			var e transcriptEntry
			if json.Unmarshal(line, &e) != nil {
				continue // a torn line is skipped, not fatal
			}
			entries = append(entries, e)
		}
		return entries, true
	}
}

func isCompactBoundary(line []byte) bool {
	if !bytes.Contains(line, []byte(`"compact_boundary"`)) {
		return false
	}
	var e transcriptEntry
	return json.Unmarshal(line, &e) == nil && e.Type == "system" && e.Subtype == "compact_boundary"
}

// readTail returns the complete lines in the last window bytes of the file, dropping a partial
// first line. whole reports that the window reached the start of the file.
func readTail(f *os.File, size, window int64) (lines [][]byte, whole bool, err error) {
	start := size - window
	if start < 0 {
		start = 0
	}
	buf := make([]byte, size-start)
	if _, err := f.ReadAt(buf, start); err != nil && err != io.EOF {
		return nil, false, err
	}
	if start > 0 {
		i := bytes.IndexByte(buf, '\n')
		if i < 0 {
			return nil, false, nil
		}
		buf = buf[i+1:]
	}
	for _, l := range bytes.Split(buf, []byte{'\n'}) {
		if len(l) > 0 {
			lines = append(lines, l)
		}
	}
	return lines, start == 0, nil
}

// staleTicketMentions returns, sorted, each ticket id the agent wrote in this turn's text that has
// no full read after the newest compaction boundary. An unreadable transcript yields nothing: the
// check fails open, because a Stop hook that can't read must not hold the session.
func staleTicketMentions(transcriptPath string) []string {
	keys := freshKeys()
	if transcriptPath == "" || len(keys) == 0 {
		return nil
	}
	idRe := regexp.MustCompile(`\b(?:` + strings.Join(keys, "|") + `)-\d+\b`)
	entries, ok := entriesSinceCompaction(transcriptPath)
	if !ok {
		return nil
	}

	boundary, turnStart := -1, -1
	for i, e := range entries {
		if e.Type == "user" && !e.IsMeta {
			bs, s := blocksOf(e.Message.Content)
			if s != "" {
				turnStart = i
				continue
			}
			for _, b := range bs {
				if b.Type == "text" {
					turnStart = i
					break
				}
			}
		}
	}

	read := map[string]bool{}
	pendingCreate := map[string]bool{}
	mentioned := map[string]bool{}
	for i := boundary + 1; i < len(entries); i++ {
		e := entries[i]
		bs, _ := blocksOf(e.Message.Content)
		for _, b := range bs {
			switch {
			case e.Type == "assistant" && b.Type == "tool_use":
				if field, ok := fullReadField(b.Name); ok {
					var in map[string]any
					if json.Unmarshal(b.Input, &in) == nil {
						if v, ok := in[field].(string); ok {
							read[v] = true
						}
					}
				}
				if b.Name == "Bash" && strings.Contains(string(b.Input), "ticket-facts") {
					for _, id := range idRe.FindAllString(string(b.Input), -1) {
						read[id] = true
					}
				}
				if b.Name == "Bash" {
					var in struct {
						Command string `json:"command"`
					}
					if json.Unmarshal(b.Input, &in) == nil {
						for _, call := range tafereelReadRe.FindAllString(in.Command, -1) {
							for _, id := range idRe.FindAllString(call, -1) {
								read[id] = true
							}
						}
					}
				}
				if isCreateTool(b.Name) {
					pendingCreate[b.ID] = true
				}
			case e.Type == "user" && b.Type == "tool_result" && pendingCreate[b.ToolUseID]:
				// Linear returns the new ticket as `identifier`; Jira passes through its REST
				// create response, `{"id":"10042","key":"ABC-24","self":"…"}`, where `id` is the
				// numeric one nobody writes in prose.
				var out struct {
					Identifier string `json:"identifier"`
					Key        string `json:"key"`
				}
				text := string(b.Content)
				var parts []contentBlock
				if json.Unmarshal(b.Content, &parts) == nil && len(parts) > 0 {
					text = parts[0].Text
				} else {
					var s string
					if json.Unmarshal(b.Content, &s) == nil {
						text = s
					}
				}
				if json.Unmarshal([]byte(text), &out) == nil {
					for _, id := range []string{out.Identifier, out.Key} {
						if id != "" {
							read[id] = true
						}
					}
				}
			case e.Type == "assistant" && b.Type == "text" && i > turnStart:
				for _, id := range idRe.FindAllString(b.Text, -1) {
					mentioned[id] = true
				}
			}
		}
	}

	var stale []string
	for id := range mentioned {
		if !read[id] {
			stale = append(stale, id)
		}
	}
	sort.Strings(stale)
	return stale
}

func freshReason(stale []string) string {
	return fmt.Sprintf("This turn names %s without a full read of %s since the last compaction. "+
		"Whatever you said about %s came from memory or a summary, which is how parked tickets got "+
		"reported as red and finished ones as open work. Read each with tafereel_brief if the task is in tafereel, "+
		"else with linear-strict get_issue, or getJiraIssue for a Jira key (parallel calls are fine), "+
		"or for Linear status run `node web/scripts/ticket-facts.mjs %s`, then "+
		"correct anything your reply got wrong before ending the turn.",
		strings.Join(stale, ", "), plural(len(stale), "it", "them"), plural(len(stale), "it", "them"),
		strings.Join(stale, " "))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
