//go:build e2e

// CLI: zoa session get.

package e2e

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("zoa session get", func() {
	for _, tgt := range targets {
		tgt := tgt

		Describe(tgt.Name, func() {
			BeforeEach(func() {
				skipUnlessSessionE2E()
			})

			It("returns not_found for a missing session id", func() {
				ctx, err := resolveSessionE2EContext(tgt.TargetType)
				Expect(err).NotTo(HaveOccurred())

				out, err := runZoaAccessExpectFailure(
					"session", "get", ctx.Deployment+"/"+sessionGetProbeRawID,
				)
				Expect(err).NotTo(HaveOccurred(), out)
				Expect(out).To(ContainSubstring("session not found"))
			})
		})
	}
})

// sessionGetJSON is the -o json envelope from zoa session get.
type sessionGetJSON struct {
	SessionID string `json:"session_id"`
	Session   struct {
		SessionID     string `json:"session_id"`
		TargetCluster string `json:"target_cluster"`
		Status        string `json:"status"`
		Reason        string `json:"reason"`
		Operator      string `json:"operator"`
	} `json:"session"`
}

func parseSessionGetJSON(out string) (*sessionGetJSON, error) {
	jsonStr := extractJSON(out)
	var resp sessionGetJSON
	if err := json.Unmarshal([]byte(jsonStr), &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}
