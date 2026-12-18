//go:build e2e

// CLI: zoa action list.

package e2e

import (
	"encoding/json"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("zoa action list", func() {
	for _, tgt := range targets {
		tgt := tgt

		Describe(tgt.Name, func() {
			It("lists executions in table format without OPERATOR column", func() {
				runAction(tgt, "get_resource", "--resource", "nodes")

				out, err := runZoa(tgt, "action", "list", "--limit", "10")
				Expect(err).NotTo(HaveOccurred(), out)
				Expect(out).To(ContainSubstring("ID"))
				Expect(out).To(ContainSubstring("ACTION"))
				Expect(strings.ToUpper(out)).NotTo(ContainSubstring("OPERATOR"))
			})

			It("lists executions in JSON format", func() {
				out, err := runZoa(tgt, "action", "list", "-o", "json", "--limit", "5")
				Expect(err).NotTo(HaveOccurred(), out)

				jsonStr := extractJSON(out)
				var list struct {
					Items []struct {
						ID       string `json:"id"`
						Action   string `json:"action"`
						Operator string `json:"operator"`
					} `json:"items"`
				}
				Expect(json.Unmarshal([]byte(jsonStr), &list)).To(Succeed(), out)
			})

			It("filters by action name", func() {
				runAction(tgt, "get_resource", "--resource", "nodes")

				out, err := runZoa(tgt, "action", "list", "-o", "json", "--action", "get_resource", "--since", "10m", "--limit", "10")
				Expect(err).NotTo(HaveOccurred(), out)

				jsonStr := extractJSON(out)
				var list struct {
					Items []struct {
						Action string `json:"action"`
					} `json:"items"`
				}
				Expect(json.Unmarshal([]byte(jsonStr), &list)).To(Succeed(), out)
				Expect(list.Items).NotTo(BeEmpty())
				for _, e := range list.Items {
					Expect(e.Action).To(Equal("get_resource"))
				}
			})
		})
	}
})
