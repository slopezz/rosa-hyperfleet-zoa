package cli

import "testing"

func TestListTableShowOperator_WhenMineList_ItShouldOmitUnlessWide(t *testing.T) {
	if listTableShowOperator(false, true) {
		t.Fatal("mine list table should omit OPERATOR")
	}
	if !listTableShowOperator(true, true) {
		t.Fatal("mine list wide should show OPERATOR")
	}
}

func TestListTableShowOperator_WhenHistory_ItShouldIncludeOperator(t *testing.T) {
	if !listTableShowOperator(false, false) {
		t.Fatal("history table should include OPERATOR")
	}
}
