package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// entriesForward is the original whole-file implementation, kept as the oracle.
func entriesForward(path string) []transcriptEntry {
	f, _ := os.Open(path)
	defer f.Close()
	var entries []transcriptEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if isCompactBoundary(line) {
			entries = nil
			continue
		}
		if !strings.Contains(string(line), `"type":"user"`) && !strings.Contains(string(line), `"type":"assistant"`) {
			continue
		}
		var e transcriptEntry
		if json.Unmarshal(line, &e) == nil {
			entries = append(entries, e)
		}
	}
	return entries
}

func TestEntriesSinceCompactionMatchesForwardReadOnASmallFixture(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.jsonl")
	body := strings.Join([]string{
		tUser("before"), tAssistantText("old CUR-1"), tCompact,
		tUser("after"), tToolUse("a", "Bash", `{"command":"x"}`), tToolResult("a", "ok"),
		`{"type":"system","subtype":"other"}`, tAssistantText("CUR-2 mentioned"),
	}, "\n") + "\n{torn"
	os.WriteFile(p, []byte(body), 0o644)
	want := entriesForward(p)
	if len(want) != 4 {
		t.Fatalf("oracle gave %d entries", len(want))
	}
	got, ok := entriesSinceCompaction(p)
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v ok=%v want %+v", got, ok, want)
	}
	for _, w := range []int64{16, 64, 200, 400} {
		got, _ := entriesSinceCompactionWindow(p, w, 1<<20)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("window %d: got %d entries want %d", w, len(got), len(want))
		}
	}
}

func TestEntriesSinceCompactionOnAHalfGigabyteTranscriptFinishesUnderASecond(t *testing.T) {
	if testing.Short() {
		t.Skip("writes a large file")
	}
	p := filepath.Join(t.TempDir(), "big.jsonl")
	f, _ := os.Create(p)
	w := bufio.NewWriterSize(f, 1<<20)
	w.WriteString(tUser("old") + "\n" + tCompact + "\n")
	filler := tToolResult("z", strings.Repeat("x", 1<<20)) + "\n"
	for i := 0; i < 400; i++ {
		w.WriteString(filler)
	}
	w.WriteString(tCompact + "\n" + tUser("latest") + "\n" + tAssistantText("CUR-7 here") + "\n")
	w.Flush()
	f.Close()
	start := time.Now()
	got, ok := entriesSinceCompaction(p)
	if d := time.Since(start); d > time.Second {
		t.Fatalf("took %v", d)
	}
	if !ok || len(got) != 2 {
		t.Fatalf("got %d entries ok=%v", len(got), ok)
	}
}
