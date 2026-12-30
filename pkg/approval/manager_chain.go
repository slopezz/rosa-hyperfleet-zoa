package approval

// managerChainReachesRoot walks manager DNs in the directory snapshot until a root UID is found.
func managerChainReachesRoot(dir Directory, startUID string, roots map[string]struct{}) bool {
	if len(roots) == 0 {
		return true
	}
	seen := map[string]struct{}{}
	uid := startUID
	for i := 0; i < 32; i++ {
		if _, ok := roots[uid]; ok {
			return true
		}
		if _, dup := seen[uid]; dup {
			return false
		}
		seen[uid] = struct{}{}
		entry, ok := dir[uid]
		if !ok {
			return false
		}
		mgr := uidFromManagerDN(entry.Manager)
		if mgr == "" || mgr == uid {
			return false
		}
		uid = mgr
	}
	return false
}
