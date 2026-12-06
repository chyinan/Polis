package control

import (
	"context"
	"sync"

	"polis/internal/kernel"
	"polis/internal/provider"
)

type EmployeeModelProvider struct {
	Provider    string                      `json:"provider"`
	Models      []provider.CodexModelOption `json:"models"`
	Unavailable string                      `json:"unavailable,omitempty"`
}

type EmployeeModelCatalog struct {
	DefaultProvider string                  `json:"defaultProvider"`
	DefaultModel    string                  `json:"defaultModel"`
	Providers       []EmployeeModelProvider `json:"providers"`
}

type EmployeeModelCatalogService interface {
	ListEmployeeModels(ctx context.Context, companyID string) (EmployeeModelCatalog, error)
}

// The group wizard uses the installed worker's default before a company exists.
// A roster editor gets the runtime that its employees actually inherit.
func (s *Service) ListEmployeeModels(ctx context.Context, companyID string) (EmployeeModelCatalog, error) {
	var company kernel.CompanyDetails
	var err error
	if companyID != "" {
		company, err = s.runtime.CompanyDetails(ctx, companyID)
		if err != nil {
			return EmployeeModelCatalog{}, err
		}
	}
	catalog := EmployeeModelCatalog{Providers: []EmployeeModelProvider{}}
	workers, ok := s.worker.(*RealProviderWorkerAdapter)
	if !ok {
		if s.worker != nil {
			catalog.DefaultProvider = s.worker.Mode()
		}
		return catalog, nil
	}
	base := workers.runtimeForCompany(company)
	catalog.DefaultProvider = provider.EmployeeRuntimeTransport(base)
	if catalog.DefaultProvider == "" {
		catalog.DefaultProvider = base.Mode()
	}
	catalog.DefaultModel = base.ExecutionProfile().Model
	var transports []string
	if workers.localCodex != nil {
		transports = []string{"codex", "opencode"}
	} else if active := provider.EmployeeRuntimeTransport(base); active != "" {
		transports = []string{active}
	}
	catalog.Providers = make([]EmployeeModelProvider, len(transports))
	var pending sync.WaitGroup
	for i, name := range transports {
		pending.Go(func() { catalog.Providers[i] = s.readEmployeeModelProvider(ctx, name) })
	}
	pending.Wait()
	if err := ctx.Err(); err != nil {
		return EmployeeModelCatalog{}, err
	}
	return catalog, nil
}

func (s *Service) readEmployeeModelProvider(ctx context.Context, name string) EmployeeModelProvider {
	group := EmployeeModelProvider{Provider: name, Models: []provider.CodexModelOption{}}
	list := provider.ListOpenCodeModels
	unavailable := "无法读取 OpenCode 模型。请检查本机 OpenCode CLI 和提供商配置后重试。"
	if name == "codex" {
		if s.modelCatalog == nil {
			group.Unavailable = "尚未配置 Codex 模型目录。"
			return group
		}
		list = s.modelCatalog.ListModels
		unavailable = "无法读取 Codex 模型。请检查本机 Codex CLI 及登录状态后重试。"
	}
	entries, err := list(ctx)
	if err != nil {
		group.Unavailable = unavailable
	} else if entries.Models != nil {
		group.Models = entries.Models
	}
	return group
}
