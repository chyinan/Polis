// pattern: Imperative Shell
package provider

// The redirect-enabled product runtimes. They are the base product runtimes
// plus polis_task_redirect, so real employees can change or withdraw the
// sub-goals they delegated. NewProductOpenCodeRuntime and NewProductFakeRuntime
// keep the pinned delegation surface.

// NewProductOpenCodeRedirectRuntime is NewProductOpenCodeRuntime with the
// redirect-enabled product surface.
func NewProductOpenCodeRedirectRuntime(model, effort string, limit int) *OpenCodeRuntime {
	r := NewOpenCodeRuntime(model, effort, limit)
	r.surface = ProductToolSurfaceWithRedirect()
	r.profile.ExecutionEnvelope = r.surface.ManifestDigest
	return r
}

// NewProductFakeRedirectRuntime is NewProductFakeRuntime with the
// redirect-enabled product surface.
func NewProductFakeRedirectRuntime(config FakeRuntimeConfig) *FakeRuntime {
	r := NewFakeRuntime(config)
	r.surface = ProductToolSurfaceWithRedirect()
	return r
}
