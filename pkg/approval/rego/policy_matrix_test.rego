package zoa.approval

import rego.v1

# Matrix tests: enforce gates, self vs peer, and E2E identity behaviour.
# Go normally short-circuits E2E self before Rego; Rego rules here document fallback semantics.

matrix_settings_all_enforce := object.union(base_settings, {
	"enforce_reviewer_directory": true,
	"enforce_reviewer_root_chain": true,
	"allow_self_approval": true,
})

matrix_peer_strict := {
	"required_title": "senior_principal",
	"enforce_title": true,
	"enforce_country": true,
}

# --- Enforce gates off (tier/catalog disabled → Go sets enforce false / skip) ---

test_enforce_directory_off_allows_unknown_peer if {
	allow with input as {
		"operator": "op_swe",
		"reviewer": "nobody",
		"self_review": false,
		"peer": peer_principal,
		"settings": object.union(base_settings, {"enforce_reviewer_directory": false}),
		"directory": dir_ic,
	}
}

test_enforce_title_off_allows_weak_title_peer if {
	allow with input as {
		"operator": "op_swe",
		"reviewer": "rev_swe",
		"self_review": false,
		"peer": object.union(peer_principal, {"enforce_title": false}),
		"settings": base_settings,
		"directory": dir_ic,
	}
}

test_fast_path_skips_all_denies if {
	allow with input as {
		"operator": "op_swe",
		"reviewer": "nobody",
		"self_review": false,
		"peer": matrix_peer_strict,
		"settings": object.union(matrix_settings_all_enforce, {"fast_path": true}),
		"directory": {},
	}
}

# --- Directory ---

test_peer_denies_reviewer_not_in_directory if {
	not allow with input as {
		"operator": "op_swe",
		"reviewer": "ghost",
		"self_review": false,
		"peer": peer_principal,
		"settings": base_settings,
		"directory": dir_ic,
	}
}

test_deny_reviewer_not_in_directory_code if {
	some d in deny with input as {
		"operator": "op_swe",
		"reviewer": "ghost",
		"self_review": false,
		"peer": peer_principal,
		"settings": base_settings,
		"directory": dir_ic,
	}
	d.code == "reviewer_not_in_directory"
}

# --- Root chain (self and peer) ---

test_self_denies_root_chain_unreachable if {
	not allow with input as {
		"operator": "bob",
		"reviewer": "bob",
		"self_review": true,
		"peer": peer_principal,
		"settings": object.union(matrix_settings_all_enforce, {
			"enforce_reviewer_root_chain": true,
			"reviewer_reaches_root": false,
		}),
		"directory": {
			"bob": {"uid": "bob", "title": "Principal Software Engineer", "manager": "", "c": "es"},
		},
	}
}

test_self_allows_root_chain_ok if {
	allow with input as {
		"operator": "bob",
		"reviewer": "bob",
		"self_review": true,
		"peer": peer_principal,
		"settings": object.union(matrix_settings_all_enforce, {
			"enforce_reviewer_root_chain": true,
			"reviewer_reaches_root": true,
		}),
		"directory": {
			"bob": {"uid": "bob", "title": "Principal Software Engineer", "manager": "", "c": "es"},
		},
	}
}

test_deny_root_chain_code if {
	some d in deny with input as {
		"operator": "op_swe",
		"reviewer": "bob",
		"self_review": false,
		"peer": peer_principal,
		"settings": object.union(base_settings, {
			"enforce_reviewer_root_chain": true,
			"reviewer_reaches_root": false,
			"root_approver_uids": ["root-approver-alpha", "root-approver-beta"],
		}),
		"directory": {
			"bob": {"uid": "bob", "title": "Principal Software Engineer", "manager": "", "c": "es"},
		},
	}
	d.code == "root_chain_unreachable"
	d.reason == "reviewer management chain does not reach a configured root approver (\"root-approver-alpha\", \"root-approver-beta\")"
}

# --- Country (self and peer) ---

test_self_denies_country_mismatch if {
	not allow with input as {
		"operator": "rev_principal",
		"reviewer": "rev_principal",
		"self_review": true,
		"peer": {
			"required_title": "principal",
			"enforce_title": true,
			"enforce_country": true,
		},
		"settings": object.union(matrix_settings_all_enforce, {
			"required_country": "us",
			"reviewer_reaches_root": true,
		}),
		"directory": dir_ic,
	}
}

test_self_allows_country_match if {
	allow with input as {
		"operator": "rev_principal",
		"reviewer": "rev_principal",
		"self_review": true,
		"peer": {
			"required_title": "principal",
			"enforce_title": true,
			"enforce_country": true,
		},
		"settings": object.union(matrix_settings_all_enforce, {
			"required_country": "es",
			"reviewer_reaches_root": true,
		}),
		"directory": dir_ic,
	}
}

test_deny_country_mismatch_code if {
	some d in deny with input as {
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
	d.code == "country_mismatch"
}

# --- Self approval gate (distinct from enforce checks) ---

test_deny_self_approval_not_allowed_code if {
	some d in deny with input as {
		"operator": "alice",
		"reviewer": "alice",
		"self_review": true,
		"peer": peer_associate,
		"settings": object.union(base_settings, {"allow_self_approval": false}),
		"directory": {
			"alice": {"uid": "alice", "title": "Associate Software Engineer", "manager": "", "c": "es"},
		},
	}
	d.code == "self_approval_not_allowed"
}

# --- Combined enforce (peer) ---

test_peer_all_enforces_happy_path if {
	allow with input as {
		"operator": "op_swe",
		"reviewer": "rev_senior_principal",
		"self_review": false,
		"peer": matrix_peer_strict,
		"settings": object.union(matrix_settings_all_enforce, {
			"reviewer_reaches_root": true,
			"required_country": "es",
		}),
		"directory": dir_ic,
	}
}

test_peer_all_enforces_fails_title if {
	not allow with input as {
		"operator": "op_swe",
		"reviewer": "rev_principal",
		"self_review": false,
		"peer": matrix_peer_strict,
		"settings": object.union(matrix_settings_all_enforce, {
			"reviewer_reaches_root": true,
			"required_country": "es",
		}),
		"directory": dir_ic,
	}
}

# --- E2E operator UID (Rego fallback; Go bypasses self before eval) ---

test_e2e_self_allow_without_fast_path_or_directory if {
	allow with input as {
		"operator": "seaplane-e2e",
		"reviewer": "seaplane-e2e",
		"self_review": true,
		"peer": matrix_peer_strict,
		"settings": object.union(matrix_settings_all_enforce, {
			"reviewer_is_e2e_operator": true,
			"fast_path": false,
			"reviewer_reaches_root": false,
			"required_country": "us",
		}),
		"directory": {},
	}
}

test_e2e_peer_reviewer_not_bypassed_not_in_directory if {
	not allow with input as {
		"operator": "op_swe",
		"reviewer": "seaplane-e2e",
		"self_review": false,
		"peer": peer_principal,
		"settings": object.union(base_settings, {
			"reviewer_is_e2e_operator": true,
			"fast_path": false,
		}),
		"directory": dir_ic,
	}
}

test_e2e_peer_reviewer_not_bypassed_title_fail if {
	not allow with input as {
		"operator": "op_swe",
		"reviewer": "seaplane-e2e",
		"self_review": false,
		"peer": peer_principal,
		"settings": object.union(base_settings, {
			"reviewer_is_e2e_operator": true,
			"fast_path": false,
		}),
		"directory": object.union(dir_ic, {
			"seaplane-e2e": {"uid": "seaplane-e2e", "title": "Software Engineer", "manager": "", "c": "es"},
		}),
	}
}