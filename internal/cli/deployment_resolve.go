package cli

import "fmt"

// resolveAccessDeployment picks the deployment for laptop Access (SSM autodiscovery).
// Boundary sessions use ZOA_API_URL only; deployment positional/flag is optional there.
// Precedence: positional arg, then --deployment, then ZOA_DEPLOYMENT_NAME (applyDeploymentFromEnv).
func resolveAccessDeployment(global *GlobalOptions, positional string) error {
	if positional != "" {
		global.Deployment = positional
	}
	applyDeploymentFromEnv(global)
	if global.APIURL != "" {
		return nil
	}
	if global.Deployment != "" {
		return nil
	}
	return fmt.Errorf(`deployment required for laptop Access (boundary uses ZOA_API_URL only)

  zoa ... history <deployment>     # names from: zoa deployments
  export ZOA_DEPLOYMENT_NAME=<deployment>
  or: --deployment <deployment>`)
}

// accessListCommandName is true for TA/BG list/history (validate deployment at RunE).
func accessListCommandName(parent, name string) bool {
	if parent != "action" && parent != "breakglass" {
		return false
	}
	return name == "list" || name == "history"
}
