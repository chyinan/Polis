package kernel

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func testMemoryStore(t *testing.T) *EmployeeMemoryStore {
	return NewEmployeeMemoryStoreFromBlobRoot(filepath.Join(t.TempDir(), "cas"))
}

func TestEmployeeMemoryRejectsUnsafeIDs(t *testing.T) {
	s := testMemoryStore(t)
	for _, id := range []string{"", "..", "a/b", `a\b`, strings.Repeat("x", 81)} {
		if err := s.AppendNote("polis-evolution", id, "x"); !errors.Is(err, ErrInvalidMemoryID) {
			t.Errorf("id %q: err = %v", id, err)
		}
	}
}

func TestEmployeeMemoryAppendsAndReads(t *testing.T) {
	s := testMemoryStore(t)
	if err := s.AppendNote("c", "emp-backend", "先跑 go build 再提交\n验证"); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendAuto("c", "emp-backend", "#165 worker_blocked"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Read("c", "emp-backend")
	if err != nil {
		t.Fatal(err)
	}
	want := "- 先跑 go build 再提交 验证\n- [auto] #165 worker_blocked\n"
	if got != want {
		t.Fatalf("memory = %q, want %q", got, want)
	}
	if other, _ := s.Read("c", "emp-frontend"); other != "" {
		t.Fatal("memory leaked across employees")
	}
}

func TestEmployeeMemoryRejectsCredentialsAndOversize(t *testing.T) {
	s := testMemoryStore(t)
	for _, e := range []string{"", "api_key=abcdef123456", "sk-" + strings.Repeat("a", 20), strings.Repeat("x", maxMemoryEntryBytes+1)} {
		if err := s.AppendNote("c", "e", e); !errors.Is(err, ErrMemoryEntry) {
			t.Errorf("entry %.20q: err = %v", e, err)
		}
	}
}

func TestEmployeeMemoryCompactsOldestAutoEntriesFirst(t *testing.T) {
	s := testMemoryStore(t)
	if err := s.AppendNote("c", "e", "重要笔记"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 400; i++ {
		if err := s.AppendAuto("c", "e", "轮次结果 "+strings.Repeat("r", 60)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AppendAuto("c", "e", "最新一轮"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Read("c", "e")
	if len(got) > MaxEmployeeMemoryBytes {
		t.Fatalf("memory is %d bytes", len(got))
	}
	if !strings.Contains(got, "- 重要笔记") || !strings.Contains(got, "最新一轮") || !strings.HasPrefix(got, compactedMarker) {
		t.Fatalf("compaction lost notes, newest entry or marker:\n%.200s", got)
	}
	if strings.Count(got, compactedMarker) != 1 {
		t.Fatal("compaction marker must not repeat")
	}
}

func TestEmployeeMemoryDisabledWithoutBlobRoot(t *testing.T) {
	var s *EmployeeMemoryStore = NewEmployeeMemoryStoreFromBlobRoot("")
	if err := s.AppendAuto("c", "e", "x"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Read("c", "e"); got != "" || err != nil {
		t.Fatal("disabled store must be a no-op")
	}
}
