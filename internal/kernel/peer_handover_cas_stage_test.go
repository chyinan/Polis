package kernel

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"polis/internal/core"
)

func TestPeerHandoverCASIgnoresUnpublishedStage(t *testing.T) {
	root := t.TempDir()
	const company = "company"
	ready := []byte("ready")
	if _, err := putBlob(root, company, ready); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(root, company, ".stage-0123456789abcdef0123456789abcdef")
	if err := os.WriteFile(stage, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}

	k := &Kernel{root: root}
	cas, err := k.PeerCASAt(t.Context(), company)
	if err != nil {
		t.Fatalf("PeerCASAt with unpublished stage: %v", err)
	}
	digest := sha256.Sum256(ready)
	want := PeerHandoverCASBlob{CompanyID: company, ContentSHA256: hex.EncodeToString(digest[:]), Size: 5}
	if len(cas) != 1 || cas[0] != want {
		t.Fatalf("PeerCASAt = %+v, want [%+v]", cas, want)
	}
	content, err := os.ReadFile(stage)
	if err != nil || string(content) != "partial" {
		t.Fatalf("stage content = %q, err = %v, want partial", content, err)
	}

	if err := os.WriteFile(filepath.Join(root, company, ".stage-invalid"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := k.PeerCASAt(t.Context(), company); !errors.Is(err, core.Integrity) {
		t.Fatalf("PeerCASAt with invalid stage name: %v, want %v", err, core.Integrity)
	}
}

func TestPeerHandoverCASRejectsSymlinkCompanyWithUnpublishedStage(t *testing.T) {
	root := t.TempDir()
	target := t.TempDir()
	const company = "company"
	stage := filepath.Join(target, ".stage-0123456789abcdef0123456789abcdef")
	if err := os.WriteFile(stage, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, company)); err != nil {
		t.Fatal(err)
	}

	k := &Kernel{root: root}
	if _, err := k.PeerCASAt(t.Context(), company); err == nil {
		t.Fatal("PeerCASAt accepted a symlink company directory")
	}
}
