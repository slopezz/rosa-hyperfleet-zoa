package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

type BreakglassActivateEvent struct {
	At        string `json:"at"`
	TaskID    string `json:"task_id"`
	SessionID string `json:"session_id,omitempty"`
}

type BreakglassRequest struct {
	RequestID        string                    `json:"id"`
	Profile          string                    `json:"profile"`
	Reason           string                    `json:"reason"`
	Operator         string                    `json:"operator"`
	Status           string                    `json:"status"`
	TargetCluster    string                    `json:"target_cluster"`
	TargetType       string                    `json:"target_type,omitempty"`
	Approval         string                    `json:"approval,omitempty"`
	ReqSignerARN     string                    `json:"req_signer_arn,omitempty"`
	ReqSessionID     string                    `json:"req_session_id,omitempty"`
	ReqTaskID        string                    `json:"req_task_id,omitempty"`
	AccountID        string                    `json:"account_id,omitempty"`
	Revision         string                    `json:"revision,omitempty"`
	CreatedAt        string                    `json:"created_at,omitempty"`
	RequestExpiresAt string                    `json:"request_expires_at,omitempty"`
	GrantExpiresAt   string                    `json:"grant_expires_at,omitempty"`
	ExpiredAt        string                    `json:"expired_at,omitempty"`
	Reviewer         string                    `json:"reviewer,omitempty"`
	ReviewedAt       string                    `json:"reviewed_at,omitempty"`
	ActivateEvents   []BreakglassActivateEvent `json:"activate_events,omitempty"`
	Kind             string                    `json:"kind,omitempty"`
}

type BreakglassProfileList struct {
	Items []ProfileMetadata `json:"items"`
	Count int               `json:"count"`
}

type ProfileRBACRule struct {
	APIGroups []string `json:"api_groups"`
	Resources []string `json:"resources"`
	Verbs     []string `json:"verbs"`
}

type ProfileMetadata struct {
	Name           string                 `json:"name"`
	Scope          string                 `json:"scope"`
	Type           string                 `json:"type"`
	Description    string                 `json:"description"`
	Authorization  map[string]interface{} `json:"authorization,omitempty"`
	Capabilities   []string               `json:"capabilities,omitempty"`
	Restrictions   []string               `json:"restrictions,omitempty"`
	IAMComposition []string               `json:"iam_composition,omitempty"`
	RBAC           []ProfileRBACRule      `json:"rbac,omitempty"`
	TargetType     string                 `json:"target_type,omitempty"`
	Examples       []string               `json:"examples,omitempty"`
}

type BreakglassRequestList struct {
	Items []BreakglassRequest `json:"items"`
	Count int                 `json:"count"`
}

type BreakglassActivateResponse struct {
	RequestID          string                 `json:"request_id"`
	ID                 string                 `json:"id"`
	Profile            string                 `json:"profile"`
	TargetCluster      string                 `json:"target_cluster"`
	Status             string                 `json:"status"`
	GrantExpiresAt     string                 `json:"grant_expires_at"`
	KubeTokenExpiresAt string                 `json:"kube_token_expires_at"`
	Kube               map[string]interface{} `json:"kube,omitempty"`
	AWS                map[string]interface{} `json:"aws,omitempty"`
	KubeToken          string                 `json:"kube_token,omitempty"`
}

func (c *Client) GetBreakglassProfile(ctx context.Context, profileName string) (*ProfileMetadata, error) {
	var resp ProfileMetadata
	if err := c.doV0(ctx, http.MethodGet, "/breakglass/profiles/"+url.PathEscape(profileName), nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) ListBreakglassProfiles(ctx context.Context, query url.Values) (*BreakglassProfileList, error) {
	path := "/breakglass/profiles"
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	var resp BreakglassProfileList
	if err := c.doV0(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) CreateBreakglassRequest(ctx context.Context, profileName, reason string) (*BreakglassRequest, error) {
	body := map[string]string{"reason": reason}
	path := "/breakglass/" + url.PathEscape(profileName) + "/requests"
	var resp BreakglassRequest
	if err := c.doV0(ctx, http.MethodPost, path, body, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) GetBreakglassRequest(ctx context.Context, id string) (*BreakglassRequest, error) {
	var resp BreakglassRequest
	if err := c.doV0(ctx, http.MethodGet, "/breakglass/requests/"+url.PathEscape(id), nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

type BreakglassListParams struct {
	Mine          bool
	Target        string
	Profile       string
	Operator      string
	Status        string
	Approval      string
	Reviewer      string
	Since         string
	ReviewedSince string
	Until         string
	Limit         int
}

func (c *Client) ListBreakglassRequests(ctx context.Context, params *BreakglassListParams) (*BreakglassRequestList, error) {
	q := url.Values{}
	if params != nil {
		if params.Mine {
			q.Set("mine", "true")
		}
		if params.Target != "" {
			q.Set("target", params.Target)
		}
		if params.Profile != "" {
			q.Set("profile", params.Profile)
		}
		if params.Operator != "" {
			q.Set("operator", params.Operator)
		}
		if params.Status != "" {
			q.Set("status", params.Status)
		}
		if params.Approval != "" {
			q.Set("approval", params.Approval)
		}
		if params.Reviewer != "" {
			q.Set("reviewer", params.Reviewer)
		}
		if params.Since != "" {
			q.Set("since", params.Since)
		}
		if params.ReviewedSince != "" {
			q.Set("reviewed_since", params.ReviewedSince)
		}
		if params.Until != "" {
			q.Set("until", params.Until)
		}
		if params.Limit > 0 {
			q.Set("limit", fmt.Sprintf("%d", params.Limit))
		}
	}
	path := "/breakglass/requests"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var resp BreakglassRequestList
	if err := c.doV0(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// ActivateBreakglass provisions access and returns credentials (POST …/activate).
func (c *Client) ActivateBreakglass(ctx context.Context, id string) (*BreakglassActivateResponse, error) {
	path := "/breakglass/requests/" + url.PathEscape(id) + "/activate"
	var resp BreakglassActivateResponse
	if err := c.doV0(ctx, http.MethodPost, path, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) ApproveBreakglass(ctx context.Context, compoundOrID string) (*BreakglassRequest, error) {
	path := "/breakglass/requests/" + url.PathEscape(compoundOrID) + "/approve"
	var resp BreakglassRequest
	if err := c.doV0(ctx, http.MethodPost, path, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) RejectBreakglass(ctx context.Context, compoundOrID string) (*BreakglassRequest, error) {
	path := "/breakglass/requests/" + url.PathEscape(compoundOrID) + "/reject"
	var resp BreakglassRequest
	if err := c.doV0(ctx, http.MethodPost, path, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) ApproveExecution(ctx context.Context, compoundOrID string) (*Execution, error) {
	path := "/trusted-actions/runs/" + url.PathEscape(compoundOrID) + "/approve"
	var resp Execution
	if err := c.doV0(ctx, http.MethodPost, path, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) RejectExecution(ctx context.Context, compoundOrID string) (*Execution, error) {
	path := "/trusted-actions/runs/" + url.PathEscape(compoundOrID) + "/reject"
	var resp Execution
	if err := c.doV0(ctx, http.MethodPost, path, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) DispatchExecution(ctx context.Context, executionID string, req *DispatchRequest) (*DispatchResponse, error) {
	longClient := c.WithTimeout(16 * time.Minute)
	var resp DispatchResponse
	path := "/trusted-actions/" + url.PathEscape(executionID) + "/run"
	if err := longClient.doV0(ctx, http.MethodPost, path, req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}
