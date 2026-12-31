package approval

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestAllowPeerApprove_WhenLoggerAttached_ItShouldEmitPolicyDecisionInfoLog(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))

	dir := Directory{
		"alice": {UID: "alice", Title: "Software Engineer"},
		"bob":   {UID: "bob", Title: "Principal Software Engineer"},
	}
	settings := Settings{EnforceReviewerDirectory: true, EnforceReviewerTitle: true}
	peer := PeerSpec{EnforceDirectory: true, EnforceTitle: true, RequiredTitle: "Principal"}

	if err := allowPeerApprove(log, "alice", "bob", peer, settings, dir); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	out := buf.String()
	for _, needle := range []string{"approval peer policy decision", "rego_allow", "rego_invoked"} {
		if !strings.Contains(out, needle) {
			t.Fatalf("expected log output to contain %q, got:\n%s", needle, out)
		}
	}
}

func TestEngine_authorizePeer_WhenLoggerAttached_ItShouldEmitDirectoryLoadedInfoLog(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))

	engine := &Engine{
		Logger: log,
		Settings: Settings{
			AllowSelfApproval: true,
			DirectoryBucket:   "test-bucket",
			DirectoryKey:      "directory.json",
		},
		Directory: Directory{
			"slopezma": {UID: "slopezma", Title: "Principal Software Engineer"},
		},
	}
	peer := PeerSpec{EnforceDirectory: true, EnforceTitle: true, RequiredTitle: "principal", EnforceRootChain: true}

	if err := engine.authorizePeer(t.Context(), "alice", "slopezma", peer); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	out := buf.String()
	if !strings.Contains(out, "approval directory loaded") {
		t.Fatalf("expected directory loaded log, got:\n%s", out)
	}
	if !strings.Contains(out, "directory_source") || !strings.Contains(out, "injected") {
		t.Fatalf("expected injected directory source in logs, got:\n%s", out)
	}
}
