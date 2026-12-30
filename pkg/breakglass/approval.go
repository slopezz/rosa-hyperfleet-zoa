package breakglass

import (
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
)

// NeedsApproval reports whether a profile requires a peer approval workflow before activate.
func NeedsApproval(auth ProfileAuthorization) bool {
	ca, err := approval.ParseCatalogApproval(auth.Approval)
	if err != nil {
		return false
	}
	return approval.NeedsWorkflow(ca)
}
