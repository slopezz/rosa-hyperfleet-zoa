//go:build e2e

// BG: kube_read (kube scope) — describe, get --wait-approval, activate + auth can-i allow/deny.

package e2e

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func breakglassKubeReadBody() string {
	return kubectlAuthCanIMustBe("argocd", "get", "pods", "yes") +
		kubectlAuthCanIMustBe("argocd", "delete", "pods", "no") +
		kubectlAuthCanIMustBe("argocd", "get", "secrets", "no")
}

var _ = Describe("zoa break-glass kube_read", Serial, func() {
	for _, tgt := range targets {
		tgt := tgt

		Describe(tgt.Name, func() {
			BeforeEach(func() {
				skipUnlessLiveProfile(tgt, "kube_read")
			})

			Context("boundary", func() {
				var deployment, targetID string

				BeforeEach(func() {
					ctx, err := resolveSessionE2EContext(tgt.TargetType)
					Expect(err).NotTo(HaveOccurred())
					deployment = ctx.Deployment
					targetID = ctx.TargetID
				})

				It("describes kube_read in the live catalog", Label("smoke"), func() {
					out := execBreakglassInBoundary(deployment, targetID, breakglassDescribeProfileScript("kube_read"), "5m")
					assertBreakglassProfileDescribeFromExec(out, "kube_read")
				})

				It("request then get --wait-approval returns approved metadata and human get matches", Label("smoke"), func() {
					out := execBreakglassInBoundary(deployment, targetID, breakglassRequestThenGetWaitScript("kube_read", reasonValue), "10m")
					Expect(extractBreakglassExecJSON(out, "wait")).NotTo(BeEmpty())
				})

				It("activates kube_read and proves allow/deny via auth can-i", Label("smoke"), func() {
					out := execBreakglassInBoundary(deployment, targetID, breakglassProfileExecScript("kube_read", reasonValue, breakglassKubeReadBody()), "10m")
					Expect(extractBreakglassExecJSON(out, "kube_read")).NotTo(BeEmpty())
					assertBreakglassPS1AfterActivate(deployment, targetID, "kube_read")
				})

			})
		})
	}
})
