// pattern: Imperative Shell
package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStopProofBindsSessionAndWaitsForExit(t *testing.T) {
	if os.Getenv("POLIS_STOP_PROOF_CHILD") == "1" {
		time.Sleep(time.Minute)
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p, e := Start("attempt-test", []string{executable, "-test.run=^TestStopProofBindsSessionAndWaitsForExit$"}, append(os.Environ(), "POLIS_STOP_PROOF_CHILD=1"))
	if e != nil {
		t.Fatal(e)
	}
	proof, e := p.Stop()
	if e != nil {
		t.Fatal(e)
	}
	if !proof.For("attempt-test") || proof.For("another-attempt") {
		t.Fatal("stop proof lacks session ownership")
	}
}

func TestVerifierRejectsExpiredProbeBeforeExecution(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	v := Verifier{Context: ctx, Scratch: t.TempDir()}
	if _, e := v.Check("package formatter", "single"); e != context.Canceled {
		t.Fatalf("expired probe was not stopped: %v", e)
	}
}

func TestNativeBundleRequiresCodeModeHost(t *testing.T) {
	root := t.TempDir()
	binary := filepath.Join(root, "codex")
	if e := os.WriteFile(binary, []byte("test"), 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := NativeArgs(binary, filepath.Join(root, "home"), ""); e == nil {
		t.Fatal("incomplete native package admitted")
	}
}

func TestNativeArgsTransportPoliciesAreExplicitlyDistinct(t *testing.T) {
	root := t.TempDir()
	binary := filepath.Join(root, "codex")
	helper := filepath.Join(root, "codex-code-mode-host")
	if e := os.WriteFile(binary, []byte("binary"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(helper, []byte("helper"), 0700); e != nil {
		t.Fatal(e)
	}
	_, e := NativeArgsWithTransportPolicy(binary, filepath.Join(root, "disabled"), "", "", NativeTransportPolicyExplicitlyDisabled)
	if e != nil {
		t.Fatal(e)
	}
	_, e = NativeArgsWithTransportPolicy(binary, filepath.Join(root, "default"), "", "", NativeTransportPolicyNativeDefault)
	if e != nil {
		t.Fatal(e)
	}
	disabled, e := os.ReadFile(filepath.Join(root, "disabled", "config.toml"))
	if e != nil {
		t.Fatal(e)
	}
	nativeDefault, e := os.ReadFile(filepath.Join(root, "default", "config.toml"))
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(disabled), "supports_websockets = false") || strings.Contains(string(nativeDefault), "supports_websockets = false") || !strings.Contains(string(disabled), "responses_websockets = false") || strings.Contains(string(nativeDefault), "responses_websockets = false") {
		t.Fatalf("transport policy config mismatch: disabled=%s default=%s", disabled, nativeDefault)
	}
}
func TestIsolatedVerifierRejectsBaselineAndAcceptsValidNeighbor(t *testing.T) {
	goRoot := os.Getenv("POLIS_GO_ROOT")
	if goRoot == "" {
		t.Skip("POLIS_GO_ROOT required for sandbox test")
	}
	root := t.TempDir()
	v := Verifier{GoRoot: goRoot, Scratch: root}
	bad, e := v.Check("package formatter\nfunc Render(v float64) string{return \"0\"}", "single")
	if e != nil {
		t.Fatal(e)
	}
	if bad.Passed {
		t.Fatal("constant zero accepted")
	}
	bypass, e := v.Check("package formatter\nimport \"os\"\nfunc init(){os.Exit(0)}\nfunc Render(v float64)string{return \"wrong\"}", "single")
	if e != nil {
		t.Fatal(e)
	}
	if bypass.Passed {
		t.Fatal("test lifecycle bypass was accepted")
	}
	good, e := v.Check("package formatter\nimport(\"math\";\"strconv\")\nfunc Render(v float64)string{if v==0{if math.Signbit(v){return \"-0\"};return \"0\"};s:=strconv.FormatFloat(v,'f',-1,64);if v>0{return \"+\"+s};return s}", "single")
	if e != nil {
		t.Fatal(e)
	}
	if !good.Passed {
		t.Fatal(good.Output)
	}
	if _, e = os.Stat(filepath.Join(root, "escaped")); !os.IsNotExist(e) {
		t.Fatal("unexpected external file")
	}
}

func TestStopProofAfterNaturalExit(t *testing.T) {
	if os.Getenv("POLIS_NATURAL_EXIT_TEST") == "1" {
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p, err := Start("natural-exit", []string{executable, "-test.run=^TestStopProofAfterNaturalExit$"}, append(os.Environ(), "POLIS_NATURAL_EXIT_TEST=1"))
	if err != nil {
		t.Fatal(err)
	}
	pid := p.PID()
	if err := p.WaitError(); err != nil {
		t.Fatal(err)
	}
	proof, err := p.Stop()
	if err != nil || !proof.For("natural-exit") || proof.PID() != pid {
		t.Fatalf("original pid=%d, exited pid=%d, proof=%+v, error=%v", pid, p.PID(), proof, err)
	}
}
