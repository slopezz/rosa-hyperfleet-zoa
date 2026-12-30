package api

import (
	"context"
	"errors"
	"fmt"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/actions"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

// ApproveExecutionRequest sets approval=approved; lifecycle stays pending until dispatch.
func ApproveExecutionRequest(ctx context.Context, eng *approval.Engine, exStore store.ExecutionStore, exec *store.Execution, reviewer string) error {
	action, ok := actions.Get(exec.Action)
	if !ok {
		return errors.New("unknown action for execution")
	}
	meta := action.Metadata()
	peer, dispatchHours, err := taPeerPolicy(meta, eng.Settings)
	if err != nil {
		return err
	}
	return eng.ApproveExecution(ctx, exStore, exec, reviewer, peer, dispatchHours)
}

// RejectExecutionRequest sets approval=rejected and status=rejected.
func RejectExecutionRequest(ctx context.Context, eng *approval.Engine, exStore store.ExecutionStore, exec *store.Execution, reviewer string) error {
	action, ok := actions.Get(exec.Action)
	if !ok {
		return errors.New("unknown action for execution")
	}
	meta := action.Metadata()
	peer, _, err := taPeerPolicy(meta, eng.Settings)
	if err != nil {
		return err
	}
	return eng.RejectExecution(ctx, exStore, exec, reviewer, peer)
}

func taPeerPolicy(meta actions.ActionMetadata, settings approval.Settings) (approval.PeerSpec, int, error) {
	ca, err := approval.ParseCatalogApproval(meta.Authorization.Approval)
	if err != nil {
		return approval.PeerSpec{}, 0, err
	}
	if !ca.RequiresPeer {
		return approval.PeerSpec{}, 0, fmt.Errorf("action %q is not configured for peer approval", meta.Name)
	}
	dispatchHours := meta.Authorization.DispatchHours
	if dispatchHours <= 0 {
		return approval.PeerSpec{}, 0, fmt.Errorf("action %q: authorization.dispatch_hours required", meta.Name)
	}
	return approval.ResolvePeerPolicy(ca.Checks, settings), dispatchHours, nil
}
