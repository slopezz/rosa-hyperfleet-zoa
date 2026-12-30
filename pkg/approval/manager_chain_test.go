package approval

import "testing"

func TestManagerChainReachesRoot_WhenChainEndsAtRoot_ItShouldReturnTrue(t *testing.T) {
	dir := Directory{
		"bob": {UID: "bob", Manager: "uid=mgr,ou=people"},
		"mgr": {UID: "mgr", Manager: "uid=ceo,ou=people"},
		"ceo": {UID: "ceo", Manager: ""},
	}
	roots := map[string]struct{}{"ceo": {}}
	if !managerChainReachesRoot(dir, "bob", roots) {
		t.Fatal("expected chain from bob to reach ceo root")
	}
}

func TestManagerChainReachesRoot_WhenChainBreaks_ItShouldReturnFalse(t *testing.T) {
	dir := Directory{
		"bob": {UID: "bob", Manager: "uid=missing,ou=people"},
	}
	roots := map[string]struct{}{"ceo": {}}
	if managerChainReachesRoot(dir, "bob", roots) {
		t.Fatal("expected false when manager is missing from directory")
	}
}
