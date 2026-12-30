package cli

// helpListVsHistory is shared Long-help text for list/history subcommands (session, action, breakglass).
const helpListVsHistory = `list — only your rows (sends mine=true; not audited). On the laptop (Access) useful
while waiting for peer approval outside a boundary session.
history — fleet-wide across operators (no mine; audited). Peers use this from Access
(e.g. --approval pending) to see the whole queue.`

// listTableShowOperator is true when human tables should include an OPERATOR column
// (history / fleet view, or list with -o wide). mine=true is zoa <pillar> list (your rows only).
func listTableShowOperator(wide, mine bool) bool {
	return wide || !mine
}
