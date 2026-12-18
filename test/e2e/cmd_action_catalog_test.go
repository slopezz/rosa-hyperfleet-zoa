//go:build e2e

// CLI: zoa action catalog. zoa action describe per action: ta_*_test.go. Unknown action error below.

package e2e

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("zoa action catalog", func() {
	for _, tgt := range targets {
		tgt := tgt

		Describe(tgt.Name, func() {
			It("lists live Trusted Actions that are declared in the catalog", Label("smoke"), func() {
				out, err := runZoa(tgt, "action", "catalog", "-o", "json")
				Expect(err).NotTo(HaveOccurred(), out)

				jsonStr := extractJSON(out)
				var list struct {
					Items []struct {
						Name string `json:"name"`
					} `json:"items"`
				}
				Expect(json.Unmarshal([]byte(jsonStr), &list)).To(Succeed(), out)

				var names []string
				for _, a := range list.Items {
					names = append(names, a.Name)
				}
				expectLiveActionsInCatalog(tgt, names)
			})

			It("lists actions in table format by default", func() {
				out, err := runZoa(tgt, "action", "catalog")
				Expect(err).NotTo(HaveOccurred(), out)
				Expect(out).To(ContainSubstring("NAME"))
				Expect(out).To(ContainSubstring("get_resource"))
			})

			It("rejects an unknown action name on describe", func() {
				out, err := runZoa(tgt, "action", "describe", "nonexistent_action")
				Expect(err).To(HaveOccurred())
				Expect(out).To(ContainSubstring("not found"))
			})
		})
	}
})
