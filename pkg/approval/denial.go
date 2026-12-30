package approval

import "errors"

// Denial is one policy rejection reason from Rego (stable code + operator-facing text).
type Denial struct {
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// PolicyDeniedError is returned when Rego denies peer approve/reject authorization.
type PolicyDeniedError struct {
	Denials []Denial
}

func (e *PolicyDeniedError) Error() string {
	if e != nil && len(e.Denials) > 0 && e.Denials[0].Reason != "" {
		return e.Denials[0].Reason
	}
	return ErrPolicyDenied.Error()
}

func (e *PolicyDeniedError) Is(target error) bool {
	return target == ErrPolicyDenied
}

// PrimaryDenial returns the first denial or nil.
func (e *PolicyDeniedError) Primary() *Denial {
	if e == nil || len(e.Denials) == 0 {
		return nil
	}
	d := e.Denials[0]
	return &d
}

// AsPolicyDenied extracts PolicyDeniedError.
func AsPolicyDenied(err error) (*PolicyDeniedError, bool) {
	var pde *PolicyDeniedError
	if errors.As(err, &pde) {
		return pde, true
	}
	return nil, false
}
