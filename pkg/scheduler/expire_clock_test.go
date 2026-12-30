package scheduler

import (
	"testing"
	"time"
)

func TestApprovalWindowCutoffPassed_WhenEmpty_ItShouldNotPass(t *testing.T) {
	now := time.Now()
	if approvalWindowCutoffPassed(now, "") {
		t.Fatal("empty cutoff should not pass")
	}
}

func TestApprovalWindowCutoffPassed_WhenFuture_ItShouldNotPass(t *testing.T) {
	now := time.Now()
	future := now.Add(time.Hour).Format(time.RFC3339Nano)
	if approvalWindowCutoffPassed(now, future) {
		t.Fatal("future cutoff should not pass")
	}
}

func TestApprovalWindowCutoffPassed_WhenPast_ItShouldPass(t *testing.T) {
	now := time.Now()
	past := now.Add(-time.Hour).Format(time.RFC3339Nano)
	if !approvalWindowCutoffPassed(now, past) {
		t.Fatal("past cutoff should pass")
	}
}

func TestApprovalWindowCutoffPassed_WhenInvalid_ItShouldNotPass(t *testing.T) {
	if approvalWindowCutoffPassed(time.Now(), "not-a-timestamp") {
		t.Fatal("invalid cutoff should not pass")
	}
}
