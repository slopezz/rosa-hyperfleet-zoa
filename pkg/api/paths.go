package api

// API version prefix for all ZOA HTTP resources (TA plane and Access plane).
const V0Prefix = "/api/v0"

// Trusted Action routes (HANDLER_MODE=api). Prefer PathAction* names in handlers; URLs unchanged.
const (
	PathTrustedActions     = V0Prefix + "/trusted-actions"
	PathActionCatalog      = PathTrustedActions // GET list + GET /{action} describe
	PathTrustedActionsRuns = V0Prefix + "/trusted-actions/runs"
	PathActionRuns         = PathTrustedActionsRuns
)

// Platform routes (HANDLER_MODE=api) — cross-cutting; not under /trusted-actions.
const (
	PathAudit = V0Prefix + "/audit"
)

// Break-glass routes (HANDLER_MODE=api). HTTP catalog path is still /profiles (CLI: breakglass catalog).
const (
	PathBreakglass         = V0Prefix + "/breakglass"
	PathBreakglassCatalog  = PathBreakglass + "/profiles"
	PathBreakglassProfiles = PathBreakglassCatalog // same URL; prefer PathBreakglassCatalog in code
	PathBreakglassRequests = PathBreakglass + "/requests"

	PathBreakglassRequestApprove = PathBreakglassRequests + "/{id}/approve"
	PathBreakglassRequestReject  = PathBreakglassRequests + "/{id}/reject"

	PathTrustedActionsRunApprove  = PathActionRuns + "/{id}/approve"
	PathTrustedActionsRunReject   = PathActionRuns + "/{id}/reject"
	PathTrustedActionsRunDispatch = PathActionRuns + "/{id}/dispatch"
)

// Access / boundary routes (HANDLER_MODE=access). Same v0 prefix and error envelope as TA routes.
const (
	PathTargets            = V0Prefix + "/targets"
	PathSessions           = V0Prefix + "/sessions"
	PathSessionsByID       = PathSessions + "/{id}"
	PathSessionsStart      = V0Prefix + "/sessions/start"
	PathSessionsTerminate  = V0Prefix + "/sessions/terminate/"
	PathSessionsJoin       = V0Prefix + "/sessions/join/"
	PathSessionsExecAttach = V0Prefix + "/sessions/exec-attached/"
)

// Operational routes (both handler modes).
const (
	PathHealth  = "/health"
	PathVersion = "/version"
)
