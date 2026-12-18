//go:build e2e

// In-boundary break-glass catalog: profiles list/filters, describe output, unknown profile.
// Offline markdown catalog: internal/cli and breakglasscatalog unit tests.

package e2e

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("zoa break-glass catalog", Serial, func() {
	for _, tgt := range targets {
		tgt := tgt

		Describe(tgt.Name, func() {
			var deployment, targetID string

			BeforeEach(func() {
				skipUnlessBreakglassE2E()
				ctx, err := resolveSessionE2EContext(tgt.TargetType)
				Expect(err).NotTo(HaveOccurred())
				deployment = ctx.Deployment
				targetID = ctx.TargetID
			})

			It("exercises live catalog list, filter, describe, and unknown profile errors", Label("full"), func() {
				skipUnlessLiveProfile(tgt, "kube_read")
				out := execBreakglassInBoundary(deployment, targetID, breakglassCatalogCombinedScript("kube_read"), "10m")
				names := parseBreakglassCatalogProfileNames(out)
				Expect(names).NotTo(BeEmpty())
				expectLiveProfilesInCatalog(tgt, names)
			})
		})
	}
})
