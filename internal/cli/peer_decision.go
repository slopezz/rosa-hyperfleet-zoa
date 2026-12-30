package cli

// preparePeerDecisionClient routes laptop peer approve/reject to Access (deployment SSM)
// when the id is deployment/<uuid>. getClient prefers ZOA_API_URL, which points at the
// regional API Lambda; the API store keys break-glass rows by raw request id only.
func preparePeerDecisionClient(global *GlobalOptions, compoundOrID string) {
	if dep := deploymentFromCompound(compoundOrID); dep != "" {
		global.Deployment = dep
		if !runningInBoundaryTask() {
			global.APIURL = ""
		}
	}
}

// peerDecisionPathID is the id placed in POST …/{id}/approve|reject. The CLI accepts
// deployment/<uuid> on the laptop for SSM routing; Lambda Function URLs decode path
// slashes so net/http {id} would otherwise capture only the deployment prefix.
func peerDecisionPathID(compoundOrID string) string {
	_, rawID, err := ParseSessionID(compoundOrID)
	if err != nil {
		return compoundOrID
	}
	return rawID
}