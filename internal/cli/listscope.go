package cli

// helpListVsHistory is shared Long-help text for list/history subcommands (session, action, breakglass).
const helpListVsHistory = `list — only your rows (API sends mine=true; list is not audited).
history — fleet-wide across operators (no mine query param; audited on the API).`

// listTableShowOperator is true when human tables should include an OPERATOR column
// (history / fleet view, or list with -o wide). mine=true is zoa <pillar> list (your rows only).
func listTableShowOperator(wide, mine bool) bool {
	return wide || !mine
}
