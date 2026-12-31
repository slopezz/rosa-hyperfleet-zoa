package zoa.approval

import rego.v1

# --- Fixtures ---

base_settings := {
	"allow_self_approval": false,
	"reviewer_is_e2e_operator": false,
	"enforce_reviewer_directory": true,
	"enforce_reviewer_root_chain": false,
	"required_country": "",
	"root_approver_uids": [],
	"fast_path": false,
}

peer_principal := {
	"required_title": "Principal",
	"enforce_title": true,
	"enforce_country": false,
}

peer_associate := {
	"required_title": "Associate",
	"enforce_title": true,
	"enforce_country": false,
}

peer_senior := {
	"required_title": "Senior",
	"enforce_title": true,
	"enforce_country": false,
}

dir_ic := {
	"op_swe": {"uid": "op_swe", "title": "Software Engineer", "manager": "", "c": "es"},
	"op_assoc": {"uid": "op_assoc", "title": "Associate Software Engineer", "manager": "", "c": "es"},
	"rev_swe": {"uid": "rev_swe", "title": "Software Engineer", "manager": "", "c": "es"},
	"rev_senior": {"uid": "rev_senior", "title": "Senior Software Engineer", "manager": "", "c": "es"},
	"rev_senior_principal": {"uid": "rev_senior_principal", "title": "Senior Principal Software Engineer", "manager": "", "c": "es"},
	"rev_principal": {"uid": "rev_principal", "title": "Principal Software Engineer", "manager": "", "c": "es"},
	"rev_dist": {"uid": "rev_dist", "title": "Distinguished Engineer", "manager": "", "c": "es"},
	"rev_dir": {"uid": "rev_dir", "title": "Director, Engineering", "manager": "", "c": "es"},
}

# --- Title rank unit tests ---

test_title_rank_standard_swe if {
	title_rank("Software Engineer") == 2
}

test_title_rank_standard_sre if {
	title_rank("Site Reliability Engineer") == 2
}

test_title_rank_standard_qe if {
	title_rank("Quality Engineer") == 2
}

test_title_rank_not_standard_without_exact if {
	title_rank("Senior Software Engineer") == 3
	title_rank("Software Engineer") == 2
}

test_title_rank_senior_not_senior_principal if {
	title_rank("Senior Software Engineer") == 3
	title_rank("Senior Principal Software Engineer") == 5
}

test_title_rank_principal_not_senior_principal if {
	title_rank("Principal Software Engineer") == 4
	title_rank("Senior Principal Software Engineer") == 5
}

test_title_rank_distinguished_ladder if {
	title_rank("Distinguished Engineer") == 6
	title_rank("Senior Distinguished Engineer") == 7
}

test_title_rank_associate if {
	title_rank("Associate Software Engineer") == 1
}

# --- Peer approve: principal minimum ---

test_peer_principal_accepts_principal if {
	allow with input as {
		"operator": "op_swe",
		"reviewer": "rev_principal",
		"self_review": false,
		"peer": peer_principal,
		"settings": base_settings,
		"directory": dir_ic,
	}
}

test_peer_principal_accepts_senior_principal if {
	allow with input as {
		"operator": "op_swe",
		"reviewer": "rev_senior_principal",
		"self_review": false,
		"peer": peer_principal,
		"settings": base_settings,
		"directory": dir_ic,
	}
}

test_peer_principal_denies_senior_only if {
	not allow with input as {
		"operator": "op_swe",
		"reviewer": "rev_senior",
		"self_review": false,
		"peer": peer_principal,
		"settings": base_settings,
		"directory": dir_ic,
	}
}

test_deny_title_below_minimum_code if {
	some d in deny with input as {
		"operator": "op_swe",
		"reviewer": "rev_senior",
		"self_review": false,
		"peer": peer_principal,
		"settings": base_settings,
		"directory": dir_ic,
	}
	d.code == "title_below_minimum"
}

test_peer_principal_denies_standard_swe if {
	not allow with input as {
		"operator": "op_swe",
		"reviewer": "rev_swe",
		"self_review": false,
		"peer": peer_principal,
		"settings": base_settings,
		"directory": dir_ic,
	}
}

test_peer_senior_accepts_senior if {
	allow with input as {
		"operator": "op_swe",
		"reviewer": "rev_senior",
		"self_review": false,
		"peer": peer_senior,
		"settings": base_settings,
		"directory": dir_ic,
	}
}

test_peer_senior_accepts_principal if {
	allow with input as {
		"operator": "op_swe",
		"reviewer": "rev_principal",
		"self_review": false,
		"peer": peer_senior,
		"settings": base_settings,
		"directory": dir_ic,
	}
}

# Associate band: substring only, not rank>=1 for plain SWE

test_peer_associate_denies_swe_reviewer if {
	not allow with input as {
		"operator": "op_assoc",
		"reviewer": "rev_swe",
		"self_review": false,
		"peer": peer_associate,
		"settings": base_settings,
		"directory": dir_ic,
	}
}

test_peer_associate_accepts_associate_reviewer if {
	allow with input as {
		"operator": "op_swe",
		"reviewer": "rev_assoc",
		"self_review": false,
		"peer": peer_associate,
		"settings": base_settings,
		"directory": object.union(dir_ic, {
			"rev_assoc": {"uid": "rev_assoc", "title": "Associate Software Engineer", "manager": "", "c": "es"},
		}),
	}
}

# People manager bypass

test_peer_people_manager_bypasses_title if {
	allow with input as {
		"operator": "op_swe",
		"reviewer": "rev_dir",
		"self_review": false,
		"peer": peer_principal,
		"settings": base_settings,
		"directory": dir_ic,
	}
}

# Self-review

test_self_review_denied_default if {
	not allow with input as {
		"operator": "alice",
		"reviewer": "alice",
		"self_review": true,
		"peer": peer_associate,
		"settings": base_settings,
		"directory": {"alice": {"uid": "alice", "title": "Associate Software Engineer", "manager": "", "c": ""}},
	}
}

test_self_review_allowed_when_flag if {
	allow with input as {
		"operator": "alice",
		"reviewer": "alice",
		"self_review": true,
		"peer": peer_principal,
		"settings": object.union(base_settings, {"allow_self_approval": true}),
		"directory": {"alice": {"uid": "alice", "title": "Principal Software Engineer", "manager": "", "c": ""}},
	}
}

test_self_review_denies_title_when_checks_active if {
	not allow with input as {
		"operator": "rev_principal",
		"reviewer": "rev_principal",
		"self_review": true,
		"peer": {
			"required_title": "senior_principal",
			"enforce_title": true,
			"enforce_country": false,
		},
		"settings": object.union(base_settings, {
			"allow_self_approval": true,
			"enforce_reviewer_title": true,
		}),
		"directory": {"rev_principal": dir_ic.rev_principal},
	}
}

test_self_review_applies_directory_check if {
	not allow with input as {
		"operator": "unknown",
		"reviewer": "unknown",
		"self_review": true,
		"peer": peer_associate,
		"settings": object.union(base_settings, {"allow_self_approval": true}),
		"directory": {},
	}
}

test_self_review_e2e_fast_path if {
	allow with input as {
		"operator": "seaplane-e2e",
		"reviewer": "seaplane-e2e",
		"self_review": true,
		"peer": peer_principal,
		"settings": object.union(base_settings, {
			"reviewer_is_e2e_operator": true,
			"fast_path": true,
		}),
		"directory": {},
	}
}

# Country

test_country_match if {
	allow with input as {
		"operator": "op_swe",
		"reviewer": "rev_principal",
		"self_review": false,
		"peer": {
			"required_title": "Principal",
			"enforce_title": true,
			"enforce_country": true,
		},
		"settings": object.union(base_settings, {"required_country": "es"}),
		"directory": dir_ic,
	}
}

test_country_mismatch if {
	not allow with input as {
		"operator": "op_swe",
		"reviewer": "rev_principal",
		"self_review": false,
		"peer": {
			"required_title": "Principal",
			"enforce_title": true,
			"enforce_country": true,
		},
		"settings": object.union(base_settings, {"required_country": "us"}),
		"directory": dir_ic,
	}
}

# Manager chain to root

test_root_chain_success if {
	allow with input as {
		"operator": "op_swe",
		"reviewer": "bob",
		"self_review": false,
		"peer": peer_principal,
		"settings": object.union(base_settings, {
			"enforce_reviewer_root_chain": true,
			"reviewer_reaches_root": true,
			"root_approver_uids": ["org-root-approver"],
		}),
		"directory": {
			"bob": {"uid": "bob", "title": "Principal Software Engineer", "manager": "uid=mgr,ou=people", "c": "es"},
		},
	}
}

test_root_chain_fails_when_breaks if {
	not allow with input as {
		"operator": "op_swe",
		"reviewer": "bob",
		"self_review": false,
		"peer": peer_principal,
		"settings": object.union(base_settings, {
			"enforce_reviewer_root_chain": true,
			"reviewer_reaches_root": false,
			"root_approver_uids": ["org-root-approver"],
		}),
		"directory": {
			"bob": {"uid": "bob", "title": "Principal Software Engineer", "manager": "uid=orphan,ou=people", "c": "es"},
		},
	}
	some d in deny with input as {
		"operator": "op_swe",
		"reviewer": "bob",
		"self_review": false,
		"peer": peer_principal,
		"settings": object.union(base_settings, {
			"enforce_reviewer_root_chain": true,
			"reviewer_reaches_root": false,
			"root_approver_uids": ["org-root-approver"],
		}),
		"directory": {
			"bob": {"uid": "bob", "title": "Principal Software Engineer", "manager": "uid=orphan,ou=people", "c": "es"},
		},
	}
	d.code == "root_chain_unreachable"
	d.reason == "reviewer management chain does not reach a configured root approver (\"org-root-approver\")"
}

# Principal IC title still ranks principal even with "Software Engineer" in name

test_principal_swe_is_rank_four if {
	title_rank("Principal Software Engineer") == 4
	band_matches("Principal Software Engineer", "principal")
}