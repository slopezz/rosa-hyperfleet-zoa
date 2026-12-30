package scheduler

import "time"

// workerPhaseExpireApproval is the reconciler/GC phase name for TA and break-glass approval-window expiry.
const workerPhaseExpireApproval = "expire_approval"

// approvalWindowCutoffPassed reports whether now is at or after cutoff (RFC3339Nano).
// Empty or unparseable cutoff is treated as not passed.
func approvalWindowCutoffPassed(now time.Time, cutoff string) bool {
	if cutoff == "" {
		return false
	}
	exp, err := time.Parse(time.RFC3339Nano, cutoff)
	if err != nil {
		return false
	}
	return !now.Before(exp)
}

// approvalWindowExpiredAt is stored on the row when the worker moves it to status=expired
// (break-glass: expired_at; TA: completed_at).
func approvalWindowExpiredAt(now time.Time) string {
	return now.Format(time.RFC3339Nano)
}
