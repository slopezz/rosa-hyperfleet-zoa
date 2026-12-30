package zoa.approval

import rego.v1

# Extra title-ladder cases: senior vs principal minima, standard exact match, distinguished.

test_min_principal_rejects_senior_not_senior_principal if {
	not band_matches("Senior Software Engineer", "principal")
}

test_min_principal_accepts_senior_principal if {
	band_matches("Senior Principal Software Engineer", "principal")
}

test_min_senior_accepts_senior if {
	band_matches("Senior Software Engineer", "senior")
}

test_min_senior_rejects_standard_swe if {
	not band_matches("Software Engineer", "senior")
}

test_standard_exact_case_insensitive if {
	title_rank("  Software Engineer ") == 2
}

test_sre_and_qe_are_standard if {
	title_rank("Site Reliability Engineer") == 2
	title_rank("Quality Engineer") == 2
}

test_unknown_title_rank_zero if {
	title_rank("Intern") == 0
	not band_matches("Intern", "senior")
}

test_min_senior_principal_requires_rank_five if {
	band_matches("Senior Principal Software Engineer", "senior_principal")
	not band_matches("Principal Software Engineer", "senior_principal")
}

test_distinguished_satisfies_principal_min if {
	band_matches("Distinguished Engineer", "principal")
}

test_senior_distinguished_highest if {
	title_rank("Senior Distinguished Engineer") == 7
	band_matches("Senior Distinguished Engineer", "distinguished")
}