package status

import (
	"strconv"
	"strings"
	"testing"
)

// A worker blocked on a permission outranks the idle prompt of the program that
// started it: the row is about what needs the person, not about the root record.
func TestAChildRecordCanBeTheOneThatNeedsTheUser(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(oscReport("idle", "app=terraform"))
	tr.Observe(oscReport("blocked", "id=build/test", "kind=permission", "msg="+b64("Approve the plan?")))
	got := tr.Snapshot()
	if got.State != Waiting || got.Kind != "permission" || got.Message != "Approve the plan?" {
		t.Fatalf("the child record did not win: %+v", got)
	}
	// app is inherited from the nearest ancestor that named one.
	if got.App != "terraform" {
		t.Fatalf("app = %q, want the root's terraform", got.App)
	}
}

// A report replaces its record completely, so a key it omits is gone.
func TestAReportReplacesItsRecordCompletely(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(oscReport("blocked", "id=a", "kind=permission", "msg="+b64("one")))
	tr.Observe(oscReport("working", "id=a", "msg="+b64("two")))
	got := tr.Snapshot()
	if got.State != Working || got.Kind != "" || got.Message != "two" {
		t.Fatalf("the second report did not replace the first: %+v", got)
	}
}

func TestClearRemovesTheRecordAndItsChildren(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(oscReport("working", "id=a"))
	tr.Observe(oscReport("working", "id=a/b"))
	tr.Observe(oscReport("working", "id=a/b/c"))
	tr.Observe(oscReport("working", "id=z"))
	tr.Observe(oscReport("clear", "id=a"))
	tr.mu.Lock()
	_, hasA := tr.records["a"]
	_, hasAB := tr.records["a/b"]
	_, hasABC := tr.records["a/b/c"]
	_, hasZ := tr.records["z"]
	tr.mu.Unlock()
	if hasA || hasAB || hasABC {
		t.Fatal("clear left a record or one of its children behind")
	}
	if !hasZ {
		t.Fatal("clear of a subtree removed a sibling record")
	}

	// The root clear removes every record.
	tr.Observe(oscReport("clear"))
	tr.mu.Lock()
	n := len(tr.records)
	tr.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d records survived a root clear", n)
	}
}

func TestAReportThatBreaksALimitIsDiscardedWhole(t *testing.T) {
	cases := []struct {
		name string
		seq  []byte
	}{
		{"bad base64", oscReport("blocked", "msg=AAAAA")},
		{"control character in the message", oscReport("blocked", "msg="+b64("a\nb"))},
		{"message past its encoded limit", oscReport("blocked", "msg="+strings.Repeat("A", maxMsgEncoded+1))},
		{"title past its decoded limit", oscReport("blocked", "title="+b64(strings.Repeat("a", maxTitleDec+1)))},
		{"invalid id", oscReport("blocked", "id=bad//id")},
		{"id too deep", oscReport("blocked", "id="+strings.Repeat("a/", maxIDDepth)+"a")},
		{"key past its limit", []byte("\x1b]7501;state=working:abcdefghijklmnopq=1\x1b\\")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr, _ := newTracker()
			// A baseline the bad report would replace if it were applied. The
			// row is waiting, not idle, so recent output cannot be mistaken for
			// the bad report's effect.
			tr.Observe(oscReport("blocked", "kind=permission", "msg="+b64("baseline")))
			tr.Observe(tc.seq)
			got := tr.Snapshot()
			if got.State != Waiting || got.Message != "baseline" || got.Kind != "permission" {
				t.Fatalf("a report that broke a limit was applied: %+v", got)
			}
		})
	}
}

func TestKindAndProgressOnlyApplyToTheStatesThatCarryThem(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(oscReport("idle", "progress=50"))
	if got := tr.Snapshot(); got.Progress != -1 {
		t.Fatalf("progress on an idle record was kept: %+v", got)
	}
	tr.Observe(oscReport("working", "kind=permission", "progress=40"))
	got := tr.Snapshot()
	if got.Kind != "" {
		t.Fatalf("kind on a working record was kept: %+v", got)
	}
	if got.Progress != 40 {
		t.Fatalf("progress on a working record was lost: %+v", got)
	}
}

// OSC 9;4 is mapped onto the root record only until a program speaks 7501: a
// mapped bar would replace the kind and message the real report put there.
func TestOSC94StopsMappingOnceAProgramReports7501(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe([]byte("\x1b]9;4;1;40\x1b\\"))
	if got := tr.Snapshot(); got.Progress != 40 {
		t.Fatalf("a bar before 7501 was not mapped: %+v", got)
	}
	tr.Observe(oscReport("blocked", "kind=permission", "msg="+b64("Approve?")))
	tr.Observe([]byte("\x1b]9;4;1;70\x1b\\"))
	got := tr.Snapshot()
	if got.Kind != "permission" || got.Message != "Approve?" {
		t.Fatalf("a mapped bar overwrote the report: %+v", got)
	}
	if got.Progress != -1 {
		t.Fatalf("a bar after 7501 changed the progress: %+v", got)
	}
}

func TestAFeatureQueryIsAnsweredWithTheFixedList(t *testing.T) {
	tr, _ := newTracker()
	var replies []string
	tr.SetReply(func(s string) { replies = append(replies, s) })
	tr.Observe([]byte("\x1b]7501;?\x1b\\"))
	if len(replies) != 1 {
		t.Fatalf("a query got %d answers, want one", len(replies))
	}
	if replies[0] != featureReply {
		t.Fatalf("answer = %q, want the fixed list", replies[0])
	}
	if strings.Contains(replies[0], "?") == false || !strings.Contains(replies[0], "states=idle,working,done,blocked,error") {
		t.Fatalf("answer does not name the states: %q", replies[0])
	}
}

func TestTheLastValueOfARepeatedKeyWins(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(oscReport("working", "msg="+b64("first"), "msg="+b64("second")))
	if got := tr.Snapshot(); got.Message != "second" {
		t.Fatalf("message = %q, want the last value", got.Message)
	}
}

func TestAProcessExitDropsWhatWasRunningAndKeepsWhatIsDone(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(oscReport("done", "id=root"))
	tr.Observe(oscReport("working", "id=worker"))
	tr.Observe(oscReport("blocked", "id=waiting", "kind=question"))
	tr.Exited()
	tr.mu.Lock()
	_, root := tr.records["root"]
	_, worker := tr.records["worker"]
	_, waiting := tr.records["waiting"]
	tr.mu.Unlock()
	if !root {
		t.Fatal("a done record did not survive the process exit")
	}
	if worker || waiting {
		t.Fatal("a working or blocked record survived the process exit")
	}
}

func TestDoneSurvivesTheNextPrompt(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(oscReport("done", "app=cargo"))
	tr.Observe([]byte("\x1b]133;A\x1b\\"))
	tr.mu.Lock()
	_, ok := tr.records[""]
	tr.mu.Unlock()
	if !ok {
		t.Fatal("a done record was dropped by the next shell prompt")
	}
	if got := tr.Snapshot(); got.State != Idle || !got.Unread {
		t.Fatalf("a done record after a prompt = %+v, want idle and unread", got)
	}
}

func TestTheRecordCapEvictsTheLeastRecentlyUpdated(t *testing.T) {
	tr, _ := newTracker()
	for i := 0; i < maxRecords+1; i++ {
		tr.Observe(oscReport("idle", "id=r"+strconv.Itoa(i)))
	}
	tr.mu.Lock()
	n := len(tr.records)
	_, oldest := tr.records["r0"]
	tr.mu.Unlock()
	if n != maxRecords {
		t.Fatalf("the tracker keeps %d records, want %d", n, maxRecords)
	}
	if oldest {
		t.Fatal("the least recently updated record was not evicted")
	}
}
