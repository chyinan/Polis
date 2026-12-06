package kernel

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPeerCASAtBeforeFirstBlob(t *testing.T) {
	root := t.TempDir()
	const company = "company"
	k := &Kernel{root: root}

	cas, err := k.PeerCASAt(t.Context(), company)
	if err != nil {
		t.Fatalf("PeerCASAt before first blob: %v", err)
	}
	if len(cas) != 0 {
		t.Fatalf("PeerCASAt before first blob = %+v, want empty list", cas)
	}
	if _, err := os.Lstat(filepath.Join(root, company)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Lstat company directory after read: %v, want not exist", err)
	}

	content := []byte("first blob")
	if _, err := putBlob(root, company, content); err != nil {
		t.Fatal(err)
	}
	cas, err = k.PeerCASAt(t.Context(), company)
	if err != nil {
		t.Fatalf("PeerCASAt after first blob: %v", err)
	}
	digest := sha256.Sum256(content)
	want := PeerHandoverCASBlob{CompanyID: company, ContentSHA256: hex.EncodeToString(digest[:]), Size: int64(len(content))}
	if len(cas) != 1 || cas[0] != want {
		t.Fatalf("PeerCASAt after first blob = %+v, want [%+v]", cas, want)
	}
}
