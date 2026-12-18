package cli

import (
	"sort"
	"strings"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/cli/targettype"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/actions"
)

func registeredActionCatalogNames() []string {
	targetType := targettype.ResolveOptional("")
	var names []string
	if targetType != "" {
		actions.SetTargetType(targetType)
		defer actions.SetTargetType("")
		for _, a := range actions.List() {
			names = append(names, a.Metadata().Name)
		}
	} else {
		for _, a := range actions.ListCatalog() {
			names = append(names, a.Metadata().Name)
		}
	}
	sort.Strings(names)
	return names
}

func completeActionCatalogNames(toComplete string) []string {
	var out []string
	for _, name := range registeredActionCatalogNames() {
		if strings.HasPrefix(name, toComplete) {
			out = append(out, name)
		}
	}
	return out
}

func actionParameterCompletions(actionName, toComplete string) []string {
	a, ok := actions.GetCatalog(actionName)
	if !ok {
		return nil
	}
	meta := a.Metadata()
	var out []string
	for _, p := range meta.Parameters {
		suggestion := p.Name + "="
		if strings.HasPrefix(suggestion, toComplete) || strings.HasPrefix(p.Name, toComplete) {
			out = append(out, suggestion)
		}
	}
	return out
}
