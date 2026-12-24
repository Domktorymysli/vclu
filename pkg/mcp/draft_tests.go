package mcp

import (
	"crypto/sha256"
	"errors"
	"sort"
	"strings"
	"sync"
)

// draftTestOutcome is how the last vclu_draft_test of a draft ended.
type draftTestOutcome string

const (
	testPassed   draftTestOutcome = "passed"
	testFailed   draftTestOutcome = "failed"
	testTimedOut draftTestOutcome = "timed out"
)

type draftTestRecord struct {
	hash    [sha256.Size]byte
	outcome draftTestOutcome
}

// draftTests is the last test result per draft path and content, in memory only (#432).
type draftTests struct {
	mu   sync.Mutex
	last map[string]draftTestRecord
}

func newDraftTests() *draftTests {
	return &draftTests{last: map[string]draftTestRecord{}}
}

func (d *draftTests) record(path, content string, o draftTestOutcome) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.last[path] = draftTestRecord{sha256.Sum256([]byte(content)), o}
}

func (d *draftTests) forget(paths []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range paths {
		delete(d.last, p)
	}
}

// why is "" when this content of the draft passed its last test, else why it did not.
func (d *draftTests) why(path, content string) string {
	d.mu.Lock()
	r, ok := d.last[path]
	d.mu.Unlock()
	switch {
	case !ok:
		return "no test"
	case r.hash != sha256.Sum256([]byte(content)):
		return "the draft changed after its last test"
	case r.outcome == testPassed:
		return ""
	default:
		return "the last test " + string(r.outcome)
	}
}

// testOutcome classifies a sandbox result: a start or draft time limit is a timeout.
func testOutcome(res *SandboxResult) draftTestOutcome {
	if res.Success {
		return testPassed
	}
	for _, e := range res.Errors {
		if strings.Contains(e, errSandboxStart.Error()) || strings.Contains(e, errSandboxDraft.Error()) {
			return testTimedOut
		}
	}
	return testFailed
}

// UntestedDraft is a draft promoted (or refused) without a passing test of its content.
type UntestedDraft struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

// untestedDrafts lists the Lua drafts among paths whose current content has no passing test.
func (s *MCPServer) untestedDrafts(paths []string) []UntestedDraft {
	var out []UntestedDraft
	for _, p := range paths {
		if !strings.HasSuffix(p, ".lua") {
			continue // only Lua can be tested
		}
		content, err := s.workspace.GetDraft(p)
		if err != nil {
			continue // reported by the validation after the rate limit, as before
		}
		if why := s.draftTests.why(p, content); why != "" {
			out = append(out, UntestedDraft{p, why})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func untestedText(u []UntestedDraft) string {
	parts := make([]string, len(u))
	for i, d := range u {
		parts[i] = d.Path + " (" + d.Why + ")"
	}
	return strings.Join(parts, ", ")
}

var errUntestedReason = errors.New("untested: true needs a reason (what the user agreed to and why the test could not run)")

// promoteCheck refuses, at the moment of writing, a draft that was tested at the check
// but changed since; untested lists the drafts allowed without a test.
func (s *MCPServer) promoteCheck(path string, untested []UntestedDraft) func(string) error {
	return func(content string) error {
		if !strings.HasSuffix(path, ".lua") {
			return nil
		}
		for _, u := range untested {
			if u.Path == path {
				return nil
			}
		}
		if why := s.draftTests.why(path, content); why != "" {
			return errors.New("not tested: " + why + "; test it again")
		}
		return nil
	}
}
