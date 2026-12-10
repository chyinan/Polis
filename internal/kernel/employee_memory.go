package kernel

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Employee long-term memory lives outside the source checkout, under the
// desktop data root, one MEMORY.md per company employee. Polis owns the file:
// employees append notes through a tool and the kernel appends round outcomes.

const (
	MaxEmployeeMemoryBytes = 16 * 1024
	maxMemoryEntryBytes    = 2 * 1024
	autoMemoryPrefix       = "- [auto] "
	noteMemoryPrefix       = "- "
)

var (
	memoryIDPattern     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)
	memorySecretPattern = regexp.MustCompile(`(?i)(-----BEGIN [A-Z ]*PRIVATE KEY|\bsk-[A-Za-z0-9_-]{16,}|(password|passwd|secret|api[_-]?key|token)\s*[=:]\s*\S{6,})`)
	ErrInvalidMemoryID  = errors.New("invalid memory owner id")
	ErrMemoryEntry      = errors.New("memory entry is empty, oversized or looks like a credential")
)

type EmployeeMemoryStore struct {
	Root string
	mu   sync.Mutex
}

// NewEmployeeMemoryStoreFromBlobRoot places memory next to the CAS directory,
// matching how the desktop lays out its data root. An empty blob root disables
// memory.
func NewEmployeeMemoryStoreFromBlobRoot(blobRoot string) *EmployeeMemoryStore {
	if strings.TrimSpace(blobRoot) == "" {
		return nil
	}
	return &EmployeeMemoryStore{Root: filepath.Join(filepath.Dir(blobRoot), "memory")}
}

func (s *EmployeeMemoryStore) path(company, employee string) (string, error) {
	if !memoryIDPattern.MatchString(company) || !memoryIDPattern.MatchString(employee) {
		return "", ErrInvalidMemoryID
	}
	return filepath.Join(s.Root, company, employee, "MEMORY.md"), nil
}

// Read returns the employee's memory, or "" when none exists or the store is
// disabled.
func (s *EmployeeMemoryStore) Read(company, employee string) (string, error) {
	if s == nil {
		return "", nil
	}
	p, err := s.path(company, employee)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return string(raw), err
}

// AppendNote records an entry written by the employee itself.
func (s *EmployeeMemoryStore) AppendNote(company, employee, entry string) error {
	return s.appendEntry(company, employee, noteMemoryPrefix, entry)
}

// AppendAuto records an entry written by Polis, such as a round outcome.
func (s *EmployeeMemoryStore) AppendAuto(company, employee, entry string) error {
	return s.appendEntry(company, employee, autoMemoryPrefix, entry)
}

func normalizeMemoryEntry(entry string) (string, error) {
	entry = strings.Join(strings.Fields(entry), " ")
	if entry == "" || len(entry) > maxMemoryEntryBytes || memorySecretPattern.MatchString(entry) {
		return "", ErrMemoryEntry
	}
	return entry, nil
}

func (s *EmployeeMemoryStore) appendEntry(company, employee, prefix, entry string) error {
	if s == nil {
		return nil
	}
	entry, err := normalizeMemoryEntry(entry)
	if err != nil {
		return err
	}
	p, err := s.path(company, employee)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	lines := memoryLines(string(current))
	lines = append(lines, prefix+entry)
	return writeMemoryFile(p, compactMemory(lines, MaxEmployeeMemoryBytes))
}

func memoryLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, strings.TrimRight(l, "\r"))
		}
	}
	return out
}

func memorySize(lines []string) int {
	n := 0
	for _, l := range lines {
		n += len(l) + 1
	}
	return n
}

const compactedMarker = autoMemoryPrefix + "已压缩较早的自动记录 "

// compactMemory drops the oldest automatic entries first, keeping one marker
// line with the running count, then the oldest notes if still over limit.
func compactMemory(lines []string, limit int) []string {
	dropped := 0
	var kept []string
	for _, l := range lines {
		if strings.HasPrefix(l, compactedMarker) {
			var n int
			fmt.Sscanf(strings.TrimPrefix(l, compactedMarker), "%d", &n)
			dropped += n
			continue
		}
		kept = append(kept, l)
	}
	withMarker := func() []string {
		if dropped == 0 {
			return kept
		}
		return append([]string{fmt.Sprintf("%s%d 条", compactedMarker, dropped)}, kept...)
	}
	for memorySize(withMarker()) > limit {
		i := -1
		for j, l := range kept {
			if strings.HasPrefix(l, autoMemoryPrefix) && j < len(kept)-1 {
				i = j
				break
			}
		}
		if i < 0 {
			if len(kept) <= 1 {
				break
			}
			i = 0
		} else {
			dropped++
		}
		kept = append(kept[:i], kept[i+1:]...)
	}
	return withMarker()
}

func writeMemoryFile(p string, lines []string) error {
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		return err
	}
	temp := p + ".tmp"
	if err := os.WriteFile(temp, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		return err
	}
	if err := os.Rename(temp, p); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}
