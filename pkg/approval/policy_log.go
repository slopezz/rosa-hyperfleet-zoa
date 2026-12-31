package approval

import "log/slog"

func logDirectoryLoaded(log *slog.Logger, source, bucket, key string, entryCount int) {
	if log == nil {
		return
	}
	attrs := []any{
		"directory_source", source,
		"entry_count", entryCount,
	}
	if source == "s3" {
		attrs = append(attrs, "directory_bucket", bucket, "directory_key", key)
	}
	log.Info("approval directory loaded", attrs...)
}

func logPeerPolicyDecision(log *slog.Logger, in PolicyInput, outcome string, regoInvoked bool, allow bool, denyCodes []string) {
	if log == nil {
		return
	}
	reviewerInDirectory, reviewerTitle := reviewerDirectoryFacts(in.Directory, in.Reviewer)
	reviewerReachesRoot := reviewerRootChainOK(in)

	attrs := []any{
		"operator", in.Operator,
		"reviewer", in.Reviewer,
		"self_review", in.SelfReview,
		"reviewer_is_e2e_operator", in.ReviewerIsE2EOperator,
		"outcome", outcome,
		"rego_invoked", regoInvoked,
		"peer_enforce_directory", in.Peer.EnforceDirectory,
		"peer_enforce_title", in.Peer.EnforceTitle,
		"peer_required_title", in.Peer.RequiredTitle,
		"peer_enforce_root_chain", in.Peer.EnforceRootChain,
		"peer_enforce_country", in.Peer.EnforceCountry,
		"skip_directory", in.SkipDirectory,
		"skip_title", in.SkipTitle,
		"skip_root", in.SkipRoot,
		"skip_country", in.SkipCountry,
		"reviewer_in_directory", reviewerInDirectory,
		"reviewer_reaches_root", reviewerReachesRoot,
		"allow_self_approval", in.Settings.AllowSelfApproval,
	}
	if reviewerTitle != "" {
		attrs = append(attrs, "reviewer_title", reviewerTitle)
	}
	if regoInvoked {
		attrs = append(attrs, "rego_allow", allow)
		if len(denyCodes) > 0 {
			attrs = append(attrs, "rego_deny_codes", denyCodes)
		}
	}
	log.Info("approval peer policy decision", attrs...)
}

func reviewerDirectoryFacts(dir Directory, reviewer string) (inDirectory bool, title string) {
	if dir == nil || reviewer == "" {
		return false, ""
	}
	entry, ok := dir[reviewer]
	if !ok {
		return false, ""
	}
	return true, entry.Title
}

func reviewerRootChainOK(in PolicyInput) bool {
	if in.SkipRoot || in.Directory == nil || in.Reviewer == "" {
		return true
	}
	if !in.Settings.EnforceReviewerRootChain && !in.Peer.EnforceRootChain {
		return true
	}
	return managerChainReachesRoot(in.Directory, in.Reviewer, in.Settings.RootApproverUIDs)
}

func denialCodes(denials []Denial) []string {
	if len(denials) == 0 {
		return nil
	}
	out := make([]string, 0, len(denials))
	for _, d := range denials {
		if d.Code != "" {
			out = append(out, d.Code)
		}
	}
	return out
}
