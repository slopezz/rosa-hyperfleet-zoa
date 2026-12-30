package actions

import (
	"context"
	"fmt"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	hostedKubeconfigNamespacePrefix = "cluster-"
	hostedKubeconfigSecretSuffix    = "-admin-kubeconfig"
	hostedKubeconfigKey             = "kubeconfig"
)

func init() {
	Register(&getHostedKubeconfigAction{})
}

type getHostedKubeconfigAction struct{}

func (a *getHostedKubeconfigAction) Metadata() ActionMetadata {
	return ActionMetadata{
		Name:          "get_hosted_kubeconfig",
		Scope:         ScopeKube,
		Type:          TypeRead,
		ExecutionMode: ExecutionModeSync,
		Description:   "Read the hosted-cluster admin kubeconfig from a management-cluster namespace and return the secret unchanged.",
		Authorization: approval.CatalogAuthorization{
			Approval: approval.WireNone,
		},
		TargetTypes:    []string{TargetTypeMC},
		TimeoutSeconds: 30,
		Examples: []string{
			"zoa action run get_hosted_kubeconfig --namespace cluster-00000000-0000-0000-0000-000000000000 --reason ROSAENG-1234",
		},
		Parameters: []ParameterDef{
			{Name: "namespace", Required: true, Description: "Hosted cluster namespace on the management cluster (cluster-<uid>). The action reads the HostedCluster in that namespace and returns the secret named <name>-admin-kubeconfig."},
		},
		RBAC: &RBACConfig{
			ClusterScoped:   false,
			NamespaceParam:  "namespace",
			AllowSecretRead: true,
			Rules: []RBACRule{
				{APIGroups: []string{"hypershift.openshift.io"}, Resources: []string{"hostedclusters"}, Verbs: []string{"get", "list"}},
				{APIGroups: []string{""}, Resources: []string{"secrets"}, Verbs: []string{"get"}},
			},
		},
	}
}

func (a *getHostedKubeconfigAction) Validate(_ context.Context, params *ExecutionParams) error {
	if err := ValidateRequiredParams(a.Metadata(), params.Params); err != nil {
		return err
	}
	namespace := strings.TrimSpace(params.Params["namespace"])
	if strings.Contains(namespace, "/") {
		return fmt.Errorf("namespace must not contain /")
	}
	if !strings.HasPrefix(namespace, hostedKubeconfigNamespacePrefix) || len(namespace) <= len(hostedKubeconfigNamespacePrefix) {
		return fmt.Errorf("namespace %q must be a hosted cluster namespace (%s<uid>)", namespace, hostedKubeconfigNamespacePrefix)
	}
	if params.TargetType != "" && params.TargetType != TargetTypeMC {
		return fmt.Errorf("get_hosted_kubeconfig runs on the management cluster")
	}
	return nil
}

func (a *getHostedKubeconfigAction) Execute(ctx context.Context, params *ExecutionParams) (*ActionResult, error) {
	if err := a.Validate(ctx, params); err != nil {
		return nil, err
	}
	if params.KubeClient == nil {
		return nil, fmt.Errorf("kubernetes client is required")
	}
	namespace := strings.TrimSpace(params.Params["namespace"])
	clusterName, err := lookupHostedClusterName(ctx, params, namespace)
	if err != nil {
		return nil, err
	}
	secretName := clusterName + hostedKubeconfigSecretSuffix
	secret, err := params.KubeClient.CoreV1().Secrets(namespace).Get(ctx, secretName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return &ActionResult{
			Success: true,
			Output:  map[string]string{"namespace": namespace},
			Summary: fmt.Sprintf("No admin kubeconfig in namespace %s", namespace),
		}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("getting secret %s/%s: %w", namespace, secretName, err)
	}
	raw := secret.Data[hostedKubeconfigKey]
	if len(raw) == 0 {
		return nil, fmt.Errorf("secret %s/%s has no %q key", namespace, secret.Name, hostedKubeconfigKey)
	}
	return &ActionResult{
		Success: true,
		Output: map[string]string{
			"namespace":  namespace,
			"name":       secret.Name,
			"kubeconfig": string(raw),
		},
		Summary: fmt.Sprintf("Read admin kubeconfig %s/%s", namespace, secret.Name),
	}, nil
}
