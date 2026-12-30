//go:build e2e

// TA: list_vpc_endpoints, describe_vpc_endpoint (aws scope)

package e2e

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("zoa action run list_vpc_endpoints", func() {
	for _, tgt := range targets {
		tgt := tgt

		Describe(tgt.Name, func() {
			BeforeEach(func() {
				skipUnlessLiveAction(tgt, "list_vpc_endpoints")
			})

			It("describes list_vpc_endpoints in the live catalog", func() {
				assertActionDescribe(tgt, "list_vpc_endpoints")
			})

			It("lists VPC endpoints in the account", func() {
				list := runAction(tgt, "list_vpc_endpoints")
				out := outputMap(list)
				Expect(out).To(HaveKey("endpoints"))
				Expect(out).To(HaveKey("count"))
			})
		})
	}
})

var _ = Describe("zoa action run describe_vpc_endpoint", func() {
	for _, tgt := range targets {
		tgt := tgt

		Describe(tgt.Name, func() {
			BeforeEach(func() {
				skipUnlessLiveAction(tgt, "describe_vpc_endpoint")
			})

			It("describes describe_vpc_endpoint in the live catalog", func() {
				assertActionDescribe(tgt, "describe_vpc_endpoint")
			})

			It("describes an existing VPC endpoint when any exist", func() {
				var id string
				var detail map[string]interface{}
				Eventually(func() bool {
					id, detail = firstDescribableVPCEndpoint(tgt)
					return detail != nil
				}, "30s", "2s").Should(BeTrue(),
					"describe_vpc_endpoint should succeed for at least one listed endpoint (override with E2E_VPC_ENDPOINT_ID)")

				Expect(id).To(HavePrefix("vpce-"))
				Expect(outputFieldString(detail, "vpcEndpointId", "VpcEndpointId", "id")).To(Equal(id))
				Expect(outputFieldString(detail, "state", "State")).NotTo(BeEmpty())
			})

			It("rejects describe without a name parameter", func() {
				out := runActionExpectFailure(tgt, "describe_vpc_endpoint")
				Expect(out).To(ContainSubstring("name"))
			})

			It("rejects a malformed VPC endpoint ID", func() {
				out := runActionExpectFailure(tgt, "describe_vpc_endpoint", "--name", "not-a-vpce-id")
				Expect(out).To(ContainSubstring("must start with"))
			})

			It("fails clearly for a nonexistent endpoint", func() {
				out := runActionExpectFailure(tgt, "describe_vpc_endpoint", "--name", "vpce-e2enonexistent00000")
				Expect(out).NotTo(BeEmpty())
			})
		})
	}
})
