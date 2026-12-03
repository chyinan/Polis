package provider

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

func TestCodexCatalogFollowsCursorAndPreservesEverySelectableID(t *testing.T) {
	var calls int
	catalog, err := listCodexModels(context.Background(), func(_ context.Context, method string, args any) (json.RawMessage, error) {
		t.Helper()
		params := args.(map[string]any)
		if method != "model/list" || params["includeHidden"] != false {
			t.Fatalf("unexpected catalog request %s %+v", method, params)
		}
		calls++
		switch calls {
		case 1:
			return json.RawMessage(`{"data":[{"model":"first","displayName":"First"},{"model":"internal","hidden":true}],"nextCursor":"page2"}`), nil
		case 2:
			if params["cursor"] != "page2" {
				t.Fatal("next cursor was lost")
			}
			return json.RawMessage(`{"data":[{"model":"first"},{"id":"second","displayName":""}]}`), nil
		default:
			t.Fatal("unexpected extra page")
			return nil, nil
		}
	})
	if err != nil || len(catalog.Models) != 2 || catalog.Models[0].Model != "first" || catalog.Models[1].DisplayName != "second" {
		t.Fatalf("bad visible catalog: %+v %v", catalog, err)
	}
}

func TestOpenCodeCatalogKeepsDistinctFullModelIDs(t *testing.T) {
	catalog := openCodeModelCatalog("provider/model\nprovider/model\nlocal/model:latest\nrouter/vendor/model\r\n/invalid\nprovider/\nstatus: mounted a/b\n")
	if len(catalog.Models) != 3 || catalog.Models[1].Model != "local/model:latest" || catalog.Models[2].Model != "router/vendor/model" {
		t.Fatalf("catalog: %+v", catalog)
	}
}

// Query the installed providers' catalogs, without starting a model turn.
func TestInstalledEmployeeModelCatalogs(t *testing.T) {
	if os.Getenv("POLIS_TEST_LOCAL_MODEL_CATALOG") != "1" {
		t.Skip("requires installed, signed-in local CLIs")
	}
	for _, source := range []struct {
		name string
		read func(context.Context) (CodexModelCatalog, error)
	}{
		{"codex", NewCodexModelCatalogReader(CodexRuntimeConfig{}).ListModels},
		{"opencode", ListOpenCodeModels},
	} {
		t.Run(source.name, func(t *testing.T) {
			catalog, err := source.read(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for _, m := range catalog.Models {
				if m.Model == "" || seen[m.Model] {
					t.Fatalf("invalid or duplicate model %q", m.Model)
				}
				seen[m.Model] = true
				t.Log(m.Model)
			}
			if len(seen) == 0 {
				t.Fatal("installed CLI reported an empty catalog")
			}
			t.Logf("%d selectable models", len(seen))
		})
	}
}
