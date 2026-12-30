package store

// Workflow approval outcome (peer decision). Not the profile catalog policy (see pkg/breakglass.ProfileAuthorization).
const (
	WorkflowApprovalNone     = "none"
	WorkflowApprovalPending  = "pending"
	WorkflowApprovalApproved = "approved"
	WorkflowApprovalRejected = "rejected"
)
