package maintenance

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
)

// A new capability's tests call new APIs, so the comparison baseline (base +
// added tests) cannot build. The receipt then carries the unmodified baseline
// suite and the candidate's new named tests.
const featureReceipt = `{
 "regressionTests":["internal/sample/feature_test.go"],
 "baseline":{"exitCode":1,"outcome":"build_failed","testsPassed":3},
 "baselineSuite":{"exitCode":0,"outcome":"passed","testsPassed":3},
 "candidate":{"exitCode":0,"outcome":"passed","testsPassed":4},
 "newTests":["polis/internal/sample.TestFeature"],
 "passed":true}`

func decodeFeatureReceipt(t *testing.T, raw string, edit func(map[string]any)) VerificationResult {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(fields)
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	var r VerificationResult
	if err := json.Unmarshal(encoded, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCheckOutcomesAcceptsFeatureEvidence(t *testing.T) {
	r := decodeFeatureReceipt(t, featureReceipt, nil)
	if err := r.checkOutcomes(false); err != nil {
		t.Fatalf("new capability with an intact baseline suite was rejected: %v", err)
	}
	if err := r.checkOutcomes(true); err != nil {
		t.Fatal(err)
	}
}

// The operator chose the wide HasRegressionEvidence rule: added test files
// that need new code to build (or pass strictly more tests) are sufficient on
// their own. The unmodified baseline suite and the recorded new test names are
// informational and do not gate promotion.
func TestCheckOutcomesWideRuleAcceptsFeatureWithoutSuite(t *testing.T) {
	for name, edit := range map[string]func(map[string]any){
		"no baseline suite": func(f map[string]any) {
			delete(f, "baselineSuite")
		},
		"failed baseline suite": func(f map[string]any) {
			f["baselineSuite"] = map[string]any{"exitCode": 1, "outcome": "test_failed", "testsPassed": 2, "testsFailed": 1}
		},
		"empty baseline suite": func(f map[string]any) {
			f["baselineSuite"] = map[string]any{"exitCode": 0, "outcome": "passed"}
		},
		"no new tests": func(f map[string]any) {
			delete(f, "newTests")
		},
		"blank new test": func(f map[string]any) {
			f["newTests"] = []string{" "}
		},
		"green baseline, candidate passes more": func(f map[string]any) {
			f["baseline"] = map[string]any{"exitCode": 0, "outcome": "passed", "testsPassed": 3}
		},
	} {
		r := decodeFeatureReceipt(t, featureReceipt, edit)
		if err := r.checkOutcomes(false); err != nil {
			t.Errorf("%s: wide rule rejected: %v", name, err)
		}
	}
}

// Even the wide rule refuses changes that prove nothing.
func TestCheckOutcomesWideRuleRejectsUnprovenFeature(t *testing.T) {
	for name, edit := range map[string]func(map[string]any){
		"no added test files": func(f map[string]any) {
			delete(f, "regressionTests")
		},
		"added tests already pass on baseline": func(f map[string]any) {
			f["baseline"] = map[string]any{"exitCode": 0, "outcome": "passed", "testsPassed": 4}
		},
	} {
		r := decodeFeatureReceipt(t, featureReceipt, edit)
		if err := r.checkOutcomes(false); !errors.Is(err, ErrInsufficientRegressionEvidence) {
			t.Errorf("%s: got %v, want insufficient evidence", name, err)
		}
	}
}

func goTestLog(t *testing.T, exit int, events ...string) VerificationRun {
	t.Helper()
	log := verificationLog{goJSON: true, text: cappedOutput{limit: 64 << 10}}
	for _, event := range events {
		if _, err := log.Write([]byte(event + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	return log.result(exit)
}

func setBaselineSuite(t *testing.T, r *VerificationResult, suite VerificationRun) {
	t.Helper()
	field := reflect.ValueOf(r).Elem().FieldByName("BaselineSuite")
	if !field.IsValid() {
		t.Fatal("verification result cannot record the unmodified baseline suite")
	}
	field.Set(reflect.ValueOf(&suite))
}

func recordedNewTests(t *testing.T, r VerificationResult) []string {
	t.Helper()
	field := reflect.ValueOf(r).FieldByName("NewTests")
	if !field.IsValid() {
		t.Fatal("verification result cannot record new capability tests")
	}
	return field.Interface().([]string)
}

func TestCompareTestsRecordsNewFeatureTests(t *testing.T) {
	const (
		buildFail   = `{"Action":"build-fail","ImportPath":"pkg [pkg.test]"}`
		oldPass     = `{"Package":"pkg","Test":"TestOld","Action":"pass"}`
		featurePass = `{"Package":"pkg","Test":"TestFeature","Action":"pass"}`
	)
	r := VerificationResult{
		RegressionTests: []string{"pkg/feature_test.go"},
		Baseline:        goTestLog(t, 1, buildFail),
		Candidate:       goTestLog(t, 0, oldPass, featurePass),
	}
	setBaselineSuite(t, &r, goTestLog(t, 0, oldPass))
	r.compareTests()
	if !r.Passed || len(r.MissingBaselineTests) != 0 {
		t.Fatalf("candidate keeping the baseline suite was rejected: %+v", r)
	}
	if got := recordedNewTests(t, r); !slices.Equal(got, []string{"pkg.TestFeature"}) {
		t.Fatalf("new tests = %v", got)
	}
	if err := r.checkOutcomes(false); err != nil {
		t.Fatalf("feature evidence from a real comparison was rejected: %v", err)
	}

	// Dropping an existing test cannot hide behind the build-failed comparison.
	dropped := VerificationResult{
		RegressionTests: []string{"pkg/feature_test.go"},
		Baseline:        goTestLog(t, 1, buildFail),
		Candidate:       goTestLog(t, 0, featurePass),
	}
	setBaselineSuite(t, &dropped, goTestLog(t, 0, oldPass))
	dropped.compareTests()
	if dropped.Passed || !slices.Equal(dropped.MissingBaselineTests, []string{"pkg.TestOld"}) || len(recordedNewTests(t, dropped)) != 0 {
		t.Fatalf("candidate without baseline test accepted: %+v", dropped)
	}
	if err := dropped.checkOutcomes(false); err == nil {
		t.Fatal("promotion accepted a candidate that dropped a baseline test")
	}
}
