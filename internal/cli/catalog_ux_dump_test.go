package cli

import (
	"bytes"
	"fmt"
	"os"
	"testing"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/cli/actioncatalog"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/cli/breakglasscatalog"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/cli/catalogauth"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/output"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/actions"
)

func TestDumpCatalogUXSamples_WhenEnvSet_ItShouldPrintFullCLIExamples(t *testing.T) {
	if os.Getenv("DUMP_UX") != "1" {
		t.Skip("set DUMP_UX=1")
	}
	phase := os.Getenv("DUMP_UX_PHASE")
	if phase == "" {
		phase = "current"
	}
	outPath := os.Getenv("DUMP_UX_OUT")
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "========== %s ==========\n", phase)

	tt := actions.TargetTypeRC
	dumpTACatalogTable(&buf, tt, phase == "after")
	dumpTADescribe(&buf, "list_vpc_endpoints", phase == "after")
	dumpTADescribe(&buf, "reboot_rds_instance", phase == "after")
	dumpBGCatalogTable(&buf, tt, phase == "after")
	dumpBGDescribe(&buf, tt, "kube_read", phase == "after")
	dumpBGDescribe(&buf, tt, "aws_read", phase == "after")

	body := buf.String()
	if outPath != "" {
		if err := os.WriteFile(outPath, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Log(body)
}

func dumpTACatalogTable(out *bytes.Buffer, tt string, after bool) {
	items, err := actioncatalog.List(tt)
	if err != nil {
		panic(err)
	}
	names := map[string]bool{
		"list_vpc_endpoints": true, "list_eks_clusters": true,
		"reboot_rds_instance": true, "delete_pod": true,
	}
	fmt.Fprint(out, "\n--- zoa action catalog (offline, target-type rc) ---\n")
	var table bytes.Buffer
	tw := output.NewTable(&table)
	if after {
		fmt.Fprintf(tw, "NAME\tSCOPE\tTYPE\tMODE\tAPPROVAL\tREQUEST_TTL\tDISPATCH_TTL\tDESCRIPTION\n")
		for _, a := range items {
			if !names[a.Name] {
				continue
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				a.Name, a.Scope, a.Type, output.Dash(a.ExecutionMode),
				output.Dash(catalogauth.TAApprovalColumn(&a)),
				output.Dash(catalogauth.TARequestColumn(&a)),
				output.Dash(catalogauth.TADispatchColumn(&a)),
				a.Description)
		}
	} else {
		fmt.Fprintf(tw, "NAME\tSCOPE\tTYPE\tMODE\tDESCRIPTION\n")
		for _, a := range items {
			if !names[a.Name] {
				continue
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
				a.Name, a.Scope, a.Type, output.Dash(a.ExecutionMode), a.Description)
		}
	}
	tw.Flush()
	out.Write(table.Bytes())
}

func dumpTADescribe(out *bytes.Buffer, name string, after bool) {
	act, err := actioncatalog.Get(actions.TargetTypeRC, name)
	if err != nil {
		panic(err)
	}
	var section bytes.Buffer
	if after {
		printDescribeHuman(act, &section)
	} else {
		printDescribeHumanLegacy(act, &section)
	}
	fmt.Fprintf(out, "\n--- zoa action describe %s (offline, target-type rc) ---\n%s", name, section.String())
}

func dumpBGCatalogTable(out *bytes.Buffer, tt string, _ bool) {
	items, err := breakglasscatalog.List(tt)
	if err != nil {
		panic(err)
	}
	fmt.Fprint(out, "\n--- zoa breakglass catalog (offline, target-type rc) ---\n")
	var table bytes.Buffer
	tw := output.NewTable(&table)
	fmt.Fprintf(tw, "NAME\tSCOPE\tTYPE\tAPPROVAL\tREQUEST_TTL\tGRANT_TTL\tCREDENTIAL_TTL\tDESCRIPTION\n")
	for _, s := range items {
		if os.Getenv("DUMP_UX_PHASE") == "current" {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				s.Name, s.Scope, s.Type,
				output.Dash(breakglasscatalog.ApprovalLegacyColumn(s)),
				output.Dash(breakglasscatalog.RequestTTL(s)),
				output.Dash(breakglasscatalog.GrantTTL(s)),
				output.Dash(breakglasscatalog.CredentialTTL(s)),
				s.Description)
		} else {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				s.Name, s.Scope, s.Type,
				output.Dash(breakglasscatalog.Approval(s)),
				output.Dash(breakglasscatalog.RequestTTL(s)),
				output.Dash(breakglasscatalog.GrantTTL(s)),
				output.Dash(breakglasscatalog.CredentialTTL(s)),
				s.Description)
		}
	}
	tw.Flush()
	out.Write(table.Bytes())
}

func dumpBGDescribe(out *bytes.Buffer, tt, name string, after bool) {
	prof, err := breakglasscatalog.Get(tt, name)
	if err != nil {
		panic(err)
	}
	var section bytes.Buffer
	if after {
		breakglasscatalog.FormatDescribeHuman(&section, prof)
	} else {
		breakglasscatalog.FormatDescribeHumanLegacy(&section, prof)
	}
	fmt.Fprintf(out, "\n--- zoa breakglass describe %s (offline, target-type rc) ---\n%s", name, section.String())
}
