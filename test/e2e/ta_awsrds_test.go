//go:build e2e

// TA: list/describe RDS instances and Aurora clusters, reboot_rds_instance (RC aws scope)

package e2e

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("zoa action run list_rds_instances", func() {
	for _, tgt := range targets {
		tgt := tgt

		Describe(tgt.Name, func() {
			BeforeEach(func() {
				skipUnlessLiveAction(tgt, "list_rds_instances")
			})

			It("describes list_rds_instances in the live catalog", func() {
				assertActionDescribe(tgt, "list_rds_instances")
			})

			It("lists RDS DB instances in the RC account", func() {
				list := runAction(tgt, "list_rds_instances")
				out := outputMap(list)
				Expect(out).To(HaveKey("instances"))
				Expect(out).To(HaveKey("count"))
			})
		})
	}
})

var _ = Describe("zoa action run describe_rds_instance", func() {
	for _, tgt := range targets {
		tgt := tgt

		Describe(tgt.Name, func() {
			BeforeEach(func() {
				skipUnlessLiveAction(tgt, "describe_rds_instance")
			})

			It("describes describe_rds_instance in the live catalog", func() {
				assertActionDescribe(tgt, "describe_rds_instance")
			})

			It("describes an existing DB instance when present", func() {
				var name string
				var detail map[string]interface{}
				Eventually(func() bool {
					name, detail = firstDescribableRDSInstance(tgt)
					return detail != nil
				}, "30s", "2s").Should(BeTrue(),
					"describe_rds_instance should succeed for at least one listed instance (override with E2E_RDS_INSTANCE_NAME)")

				Expect(outputFieldString(detail, "dbInstanceIdentifier", "DBInstanceIdentifier")).To(Equal(name))
				Expect(outputFieldString(detail, "dbInstanceStatus", "DBInstanceStatus")).NotTo(BeEmpty())
			})

			It("rejects describe without a name parameter", func() {
				out := runActionExpectFailure(tgt, "describe_rds_instance")
				Expect(out).To(ContainSubstring("name"))
			})

			It("fails clearly for a nonexistent instance", func() {
				out := runActionExpectFailure(tgt, "describe_rds_instance", "--name", "e2e-nonexistent-db-zoa")
				Expect(out).NotTo(BeEmpty())
			})
		})
	}
})

var _ = Describe("zoa action run list_rds_clusters", func() {
	for _, tgt := range targets {
		tgt := tgt

		Describe(tgt.Name, func() {
			BeforeEach(func() {
				skipUnlessLiveAction(tgt, "list_rds_clusters")
			})

			It("describes list_rds_clusters in the live catalog", func() {
				assertActionDescribe(tgt, "list_rds_clusters")
			})

			It("lists RDS/Aurora clusters in the RC account", func() {
				list := runAction(tgt, "list_rds_clusters")
				out := outputMap(list)
				Expect(out).To(HaveKey("clusters"))
				Expect(out).To(HaveKey("count"))
			})
		})
	}
})

var _ = Describe("zoa action run describe_rds_cluster", func() {
	for _, tgt := range targets {
		tgt := tgt

		Describe(tgt.Name, func() {
			BeforeEach(func() {
				skipUnlessLiveAction(tgt, "describe_rds_cluster")
			})

			It("describes describe_rds_cluster in the live catalog", func() {
				assertActionDescribe(tgt, "describe_rds_cluster")
			})

			It("describes the first cluster when any exist", func() {
				list := runAction(tgt, "list_rds_clusters")
				out := outputMap(list)
				clusters, _ := out["clusters"].([]interface{})
				if len(clusters) == 0 {
					Skip("no RDS DB clusters in this RC account/region")
				}
				row, ok := clusters[0].(map[string]interface{})
				Expect(ok).To(BeTrue())
				name := outputFieldString(row, "name", "dbClusterIdentifier", "DBClusterIdentifier")
				Expect(name).NotTo(BeEmpty())

				describe := runAction(tgt, "describe_rds_cluster", "--name", name)
				detail := outputMap(describe)
				Expect(outputFieldString(detail, "dbClusterIdentifier", "DBClusterIdentifier")).To(Equal(name))
			})

			It("rejects describe without a name parameter", func() {
				out := runActionExpectFailure(tgt, "describe_rds_cluster")
				Expect(out).To(ContainSubstring("name"))
			})
		})
	}
})

var _ = Describe("zoa action run reboot_rds_instance", func() {
	for _, tgt := range targets {
		tgt := tgt

		Describe(tgt.Name, func() {
			BeforeEach(func() {
				skipUnlessLiveAction(tgt, "reboot_rds_instance")
			})

			It("describes reboot_rds_instance in the live catalog", func() {
				assertActionDescribe(tgt, "reboot_rds_instance")
			})

			It("dry-run: describes the target instance without peer approval or reboot", func() {
				name, detail := firstDescribableRDSInstance(tgt)
				if detail == nil {
					Skip("no RDS DB instance to dry-run against (set E2E_RDS_INSTANCE_NAME)")
				}

				exec := runAction(tgt, "reboot_rds_instance", "--name", name, "--dry-run")
				Expect(exec["status"]).To(Equal("succeeded"))
				Expect(exec["action"]).To(Equal("describe_rds_instance"), "dry-run must run the read TA, not reboot")
				Expect(exec["requested_action"]).To(Equal("reboot_rds_instance"))
				Expect(exec["dry_run"]).To(BeTrue())

				gotName := outputFieldString(outputMap(exec), "dbInstanceIdentifier", "DBInstanceIdentifier")
				Expect(gotName).To(Equal(name))
			})

			It("rejects reboot without a name parameter", func() {
				out := runActionExpectFailure(tgt, "reboot_rds_instance")
				Expect(out).To(ContainSubstring("name"))
			})
		})
	}
})
