package maintenance

import (
	"strconv"
	"testing"
)

func TestVerificationInventoryAllowsRepeatedTestAtCapacity(t *testing.T) {
	log := verificationLog{goJSON: true, executed: make(map[string]struct{})}
	for i := 0; i < 16384; i++ {
		log.executed["sample.Test"+strconv.Itoa(i)] = struct{}{}
	}

	log.consumeLine([]byte(`{"Action":"pass","Package":"sample","Test":"Test0"}`))
	if got := log.result(0).Outcome; got != "passed" {
		t.Fatalf("repeated test at capacity: got %q, want passed", got)
	}

	log.consumeLine([]byte(`{"Action":"pass","Package":"sample","Test":"TestNew"}`))
	if got := log.result(0).Outcome; got != "incomplete_test_inventory" {
		t.Fatalf("new test at capacity: got %q, want incomplete_test_inventory", got)
	}
}
