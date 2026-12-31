# ZOA peer approval — title IC ladder uses ordered rules, not one naive regex.
package zoa.approval

import rego.v1

default allow := false

allow if {
	input.settings.fast_path
}

allow if {
	not input.settings.fast_path
	input.self_review
	input.settings.reviewer_is_e2e_operator
}

allow if {
	not input.settings.fast_path
	input.self_review
	count(deny) == 0
	input.settings.allow_self_approval
}

allow if {
	not input.settings.fast_path
	not input.self_review
	count(deny) == 0
}

# ---------------------------------------------------------------------------
# Deny reasons (stable codes for HTTP/CLI)
# ---------------------------------------------------------------------------

deny contains msg if {
	not input.settings.fast_path
	input.self_review
	not input.settings.reviewer_is_e2e_operator
	not input.settings.allow_self_approval
	msg := {
		"code": "self_approval_not_allowed",
		"reason": "requester cannot approve own request",
	}
}

deny contains msg if {
	not input.settings.fast_path
	input.settings.enforce_reviewer_directory
	not input.directory[input.reviewer]
	msg := {
		"code": "reviewer_not_in_directory",
		"reason": sprintf("reviewer %q is not in the approval directory", [input.reviewer]),
	}
}

deny contains msg if {
	not input.settings.fast_path
	input.directory[input.reviewer]
	not country_ok(input.reviewer)
	msg := {
		"code": "country_mismatch",
		"reason": sprintf("reviewer country does not match required %q", [input.settings.required_country]),
	}
}

deny contains msg if {
	not input.settings.fast_path
	entry := input.directory[input.reviewer]
	entry
	input.peer.enforce_title
	not title_satisfies_peer(entry.title, input.self_review)
	msg := {
		"code": "title_below_minimum",
		"reason": sprintf("reviewer title does not meet minimum level %q", [input.peer.required_title]),
	}
}

deny contains msg if {
	not input.settings.fast_path
	input.settings.enforce_reviewer_root_chain
	not input.settings.reviewer_reaches_root
	msg := {
		"code": "root_chain_unreachable",
		"reason": root_chain_unreachable_reason,
	}
}

# Stable order for operator-facing deny text (Go may pass unsorted slice).
sorted_root_approver_uids := sort(input.settings.root_approver_uids)

root_chain_unreachable_reason := reason_text if {
	count(sorted_root_approver_uids) > 0
	quoted := concat(", ", [sprintf("%q", [uid]) | some uid in sorted_root_approver_uids])
	reason_text := sprintf("reviewer management chain does not reach a configured root approver (%s)", [quoted])
}

root_chain_unreachable_reason := "reviewer management chain does not reach a configured root approver" if {
	count(sorted_root_approver_uids) == 0
}

# ---------------------------------------------------------------------------
# Title requirements (peer.required_title comma-separated band keywords)
# ---------------------------------------------------------------------------

title_satisfies_peer(title, is_self) if {
	not input.peer.enforce_title
}

title_satisfies_peer(title, is_self) if {
	input.peer.enforce_title
	is_self
	satisfies_required_title(title, input.peer.required_title)
}

title_satisfies_peer(title, is_self) if {
	input.peer.enforce_title
	not is_self
	is_people_manager(title)
}

title_satisfies_peer(title, is_self) if {
	input.peer.enforce_title
	not is_self
	not is_people_manager(title)
	satisfies_required_title(title, input.peer.required_title)
}

satisfies_required_title(title, required) if {
	bands := split_bands(required)
	some b in bands
	band_matches(title, b)
}

split_bands(s) := bands if {
	bands := [b |
		some raw in split(s, ",")
		b := lower(trim_space(raw))
		b != ""
	]
}

band_matches(title, "associate") if {
	contains(lower(trim_space(title)), "associate")
}

band_matches(title, b) if {
	b != "associate"
	r_min := rank_from_band(b)
	r_min > 0
	title_rank(title) >= r_min
}

rank_from_band("standard") := 2
rank_from_band("senior") := 3
rank_from_band("principal") := 4
rank_from_band("senior_principal") := 5
rank_from_band("distinguished") := 6
rank_from_band("senior_distinguished") := 7

default title_rank(_) := 0

title_rank(title) := r if {
	t := lower(trim_space(title))
	r := title_rank_ordered(t)
	r > 0
}

title_rank_ordered(t) := 7 if {
	contains(t, "senior distinguished")
}

title_rank_ordered(t) := 6 if {
	contains(t, "distinguished")
	not contains(t, "senior distinguished")
}

title_rank_ordered(t) := 5 if {
	contains(t, "senior principal")
}

title_rank_ordered(t) := 4 if {
	contains(t, "principal")
	not contains(t, "senior principal")
}

title_rank_ordered(t) := 3 if {
	contains(t, "senior")
	not contains(t, "senior principal")
	not contains(t, "senior distinguished")
}

title_rank_ordered(t) := 1 if {
	contains(t, "associate")
}

title_rank_ordered(t) := 2 if {
	standard_title_exact(t)
}

standard_title_exact(t) if {
	t in standard_titles
}

standard_titles := {
	"software engineer",
	"site reliability engineer",
	"quality engineer",
}

is_people_manager(title) if {
	t := lower(trim_space(title))
	manager_marker(t)
	not ic_engineer_manager_false_positive(t)
}

manager_marker(t) if {
	contains(t, "director")
}

manager_marker(t) if {
	contains(t, "vice president")
}

manager_marker(t) if {
	contains(t, "vp,")
}

manager_marker(t) if {
	contains(t, "head of")
}

manager_marker(t) if {
	contains(t, "manager")
}

ic_engineer_manager_false_positive(t) if {
	contains(t, "manager")
	contains(t, "software engineer")
}

country_ok(uid) if {
	not input.peer.enforce_country
}

country_ok(uid) if {
	input.peer.enforce_country
	required := lower(trim_space(input.settings.required_country))
	required == ""
}

country_ok(uid) if {
	input.peer.enforce_country
	required := lower(trim_space(input.settings.required_country))
	required != ""
	entry := input.directory[uid]
	lower(trim_space(entry.c)) == required
}

root_chain_ok(uid) if {
	not input.settings.enforce_reviewer_root_chain
}

root_chain_ok(uid) if {
	input.settings.enforce_reviewer_root_chain
	input.settings.reviewer_reaches_root
}