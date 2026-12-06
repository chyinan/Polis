package maintenance

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

func TestBuildApprovedPages(t *testing.T) {
	revision := os.Getenv("POLIS_TEST_UI_COMMIT")
	if revision == "" {
		t.Skip("requires a local UI verifier and pinned source")
	}
	e := Engine{Repository: os.Getenv("POLIS_MAINTENANCE_REPOSITORY"), StateRoot: t.TempDir()}
	data, err := e.BuildPages(context.Background(), revision)
	if err != nil {
		t.Fatal(err)
	}
	var bundle struct{ JS, CSS string }
	if json.Unmarshal(data, &bundle) != nil || bundle.JS == "" || bundle.CSS == "" {
		t.Fatal("empty bundle")
	}
}
