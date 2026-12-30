package api

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/breakglass"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

// ApproveBreakglassRequest transitions approval to approved; lifecycle stays pending until activate.
func ApproveBreakglassRequest(ctx context.Context, eng *approval.Engine, bgStore store.BreakglassStore, req *store.BreakglassRequest, reviewer string) error {
	def, ok := breakglass.Get(req.Profile)
	if !ok {
		return fmt.Errorf("break-glass profile %q not found", req.Profile)
	}
	peer, grantHours, err := breakglassPeerPolicy(def, eng.Settings)
	if err != nil {
		return err
	}
	return eng.ApproveBreakglass(ctx, bgStore, req, reviewer, peer, grantHours)
}

// RejectBreakglassRequest transitions approval=rejected and status=rejected.
func RejectBreakglassRequest(ctx context.Context, eng *approval.Engine, bgStore store.BreakglassStore, req *store.BreakglassRequest, reviewer string) error {
	def, ok := breakglass.Get(req.Profile)
	if !ok {
		return fmt.Errorf("break-glass profile %q not found", req.Profile)
	}
	peer, _, err := breakglassPeerPolicy(def, eng.Settings)
	if err != nil {
		return err
	}
	return eng.RejectBreakglass(ctx, bgStore, req, reviewer, peer)
}

func breakglassPeerPolicy(def *breakglass.Definition, settings approval.Settings) (approval.PeerSpec, int, error) {
	ca, err := approval.ParseCatalogApproval(def.Metadata.Authorization.Approval)
	if err != nil {
		return approval.PeerSpec{}, 0, err
	}
	if !ca.RequiresPeer {
		return approval.PeerSpec{}, 0, fmt.Errorf("profile %q is not configured for peer approval", def.Metadata.Name)
	}
	grantHours := def.Metadata.Authorization.GrantHours
	if grantHours <= 0 {
		return approval.PeerSpec{}, 0, fmt.Errorf("profile %q: authorization.grant_hours required", def.Metadata.Name)
	}
	return approval.ResolvePeerPolicy(ca.Checks, settings), grantHours, nil
}

func breakglassGrantStillValid(req *store.BreakglassRequest) bool {
	if req == nil || req.Status != store.StatusActive || req.Approval != store.WorkflowApprovalApproved {
		return false
	}
	if req.GrantExpiresAt == "" {
		return true
	}
	exp, err := time.Parse(time.RFC3339Nano, req.GrantExpiresAt)
	if err != nil {
		return false
	}
	return time.Now().Before(exp)
}

func breakglassGrantRemaining(req *store.BreakglassRequest) time.Duration {
	if req == nil || req.GrantExpiresAt == "" {
		return 4 * time.Hour
	}
	exp, err := time.Parse(time.RFC3339Nano, req.GrantExpiresAt)
	if err != nil {
		return 0
	}
	return time.Until(exp)
}

// breakglassGrantActivatable is true when activate could issue credentials (same floor as grant_too_short).
func breakglassGrantActivatable(req *store.BreakglassRequest) bool {
	if !breakglassGrantStillValid(req) {
		return false
	}
	def, ok := breakglass.Get(req.Profile)
	if !ok {
		return true
	}
	remaining := breakglassGrantRemaining(req)
	_, err := breakglass.CredentialDurationForGrant(def.Metadata.Scope, remaining)
	return err == nil
}

func findActiveBreakglassGrant(ctx context.Context, bgStore store.BreakglassStore, operator, profile, target string) (*store.BreakglassRequest, error) {
	items, err := bgStore.QueryByTargetAndStatus(ctx, target, store.StatusActive)
	if err != nil {
		return nil, err
	}
	for _, req := range items {
		if req.Operator != operator || req.Profile != profile {
			continue
		}
		if breakglassGrantActivatable(req) {
			return req, nil
		}
	}
	return nil, nil
}

func writeBreakglassGrantAlreadyActive(w http.ResponseWriter, existing *store.BreakglassRequest) {
	id := existing.RequestID
	msg := fmt.Sprintf("request active id %s; activate with: zoa breakglass activate %s", id, id)
	writeJSON(w, http.StatusConflict, map[string]interface{}{
		"kind":             "Error",
		"code":             "grant_already_active",
		"reason":           msg,
		"request_id":       id,
		"grant_expires_at": existing.GrantExpiresAt,
	})
}
