package control

import (
	"context"
	"path/filepath"
	"testing"

	"polis/internal/provider"
)

type exampleEmployeeCatalog struct{}

func (exampleEmployeeCatalog) ListModels(context.Context) (provider.CodexModelCatalog, error) {
	return provider.CodexModelCatalog{Models: []provider.CodexModelOption{{Model: "model-a", DisplayName: "Model A"}}}, nil
}

func TestEmployeeModelCatalogReflectsDispatchableTransports(t *testing.T) {
	t.Setenv("POLIS_OPENCODE_BINARY", filepath.Join(t.TempDir(), "absent-employee-runtime"))
	config := provider.CodexRuntimeConfig{Model: "team-default"}
	workers := &RealProviderWorkerAdapter{runtime: provider.NewCodexRuntime(config), localCodex: &config}
	s := NewService(nil, workers, exampleEmployeeCatalog{})
	catalog, err := s.ListEmployeeModels(context.Background(), "")
	if err != nil || catalog.DefaultProvider != "codex" || catalog.DefaultModel != "team-default" || len(catalog.Providers) != 2 {
		t.Fatalf("local catalog: %+v, %v", catalog, err)
	}
	if len(catalog.Providers[0].Models) != 1 || catalog.Providers[0].Unavailable != "" || catalog.Providers[1].Provider != "opencode" || catalog.Providers[1].Unavailable == "" {
		t.Fatalf("isolated provider failures: %+v", catalog.Providers)
	}
	workers.localCodex = nil
	catalog, err = s.ListEmployeeModels(context.Background(), "")
	if err != nil || len(catalog.Providers) != 1 || catalog.Providers[0].Provider != "codex" {
		t.Fatalf("fixed transport: %+v %v", catalog, err)
	}
	s = NewService(nil, NewDeterministicWorkerAdapter(nil), exampleEmployeeCatalog{})
	catalog, err = s.ListEmployeeModels(context.Background(), "")
	if err != nil || catalog.DefaultProvider != "deterministic" || len(catalog.Providers) != 0 {
		t.Fatalf("inherit-only catalog: %+v %v", catalog, err)
	}
}
