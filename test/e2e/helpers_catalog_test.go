//go:build e2e

// Trusted Action catalog assertions (laptop → API Lambda). Break-glass catalog helpers
// live in helpers_breakglass_test.go (in-boundary).

package e2e

import (
	"encoding/json"

	. "github.com/onsi/gomega"
)

// assertActionDescribe checks zoa action describe <action> against the live API catalog.
func assertActionDescribe(tgt target, action string) {
	out, err := runZoa(tgt, "action", "describe", action, "-o", "json")
	Expect(err).NotTo(HaveOccurred(), out)

	jsonStr := extractJSON(out)
	var meta struct {
		Name        string `json:"name"`
		Scope       string `json:"scope"`
		Type        string `json:"type"`
		Description string `json:"description"`
	}
	Expect(json.Unmarshal([]byte(jsonStr), &meta)).To(Succeed(), out)
	Expect(meta.Name).To(Equal(action))
	Expect(meta.Scope).NotTo(BeEmpty())
	Expect(meta.Type).NotTo(BeEmpty())
	Expect(meta.Description).NotTo(BeEmpty())
}
