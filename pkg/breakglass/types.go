package breakglass

import (
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/actions"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
	catalogpkg "github.com/openshift-online/rosa-seaplane-zoa/pkg/catalog"
)

const (
	ScopeKube = catalogpkg.ScopeKube
	ScopeAWS  = catalogpkg.ScopeAWS

	TypeRead     = catalogpkg.TypeRead
	TypeWrite    = catalogpkg.TypeWrite
	TypeElevated = catalogpkg.TypeElevated
)

// ProfileAuthorization is catalog authorization for a break-glass profile (snapshotted on create).
type ProfileAuthorization = approval.CatalogAuthorization

// ProfileMetadata is returned by list/describe profile APIs.
type ProfileMetadata struct {
	Name           string               `json:"name"`
	Scope          string               `json:"scope"`
	Type           string               `json:"type"`
	Description    string               `json:"description"`
	Authorization  ProfileAuthorization `json:"authorization"`
	Capabilities   []string             `json:"capabilities,omitempty"`
	Restrictions   []string             `json:"restrictions,omitempty"`
	TargetTypes    []string             `json:"target_types,omitempty"`
	IAMComposition []string             `json:"iam_composition,omitempty"`
	Examples       []string             `json:"examples,omitempty"`
}

// Definition compiles RBAC / AWS wiring for a break-glass profile.
type Definition struct {
	Metadata ProfileMetadata
	RBAC     func(targetType string) []actions.RBACRule
}
