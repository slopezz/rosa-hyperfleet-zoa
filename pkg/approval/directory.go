package approval

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// DirectoryEntry is one operator in the interim LDAP-shaped snapshot.
type DirectoryEntry struct {
	UID     string `json:"uid"`
	Title   string `json:"title"`
	Manager string `json:"manager"`
	Country string `json:"c"`
}

// Directory maps uid → entry.
type Directory map[string]DirectoryEntry

// S3Getter loads directory.json from central S3.
type S3Getter interface {
	GetObject(ctx context.Context, params *s3.GetObjectInput, optFns ...func(*s3.Options)) (*s3.GetObjectOutput, error)
}

// LoadDirectoryFromS3 fetches and parses directory.json (fail closed on errors).
func LoadDirectoryFromS3(ctx context.Context, client S3Getter, bucket, key string) (Directory, error) {
	if bucket == "" || key == "" {
		return nil, fmt.Errorf("approval directory bucket or key not configured")
	}
	out, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: &bucket,
		Key:    &key,
	})
	if err != nil {
		return nil, fmt.Errorf("get approval directory: %w", err)
	}
	defer out.Body.Close()
	data, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, fmt.Errorf("read approval directory: %w", err)
	}
	var entries []DirectoryEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("parse approval directory: %w", err)
	}
	dir := make(Directory, len(entries))
	for _, e := range entries {
		uid := strings.TrimSpace(e.UID)
		if uid == "" {
			continue
		}
		dir[uid] = e
	}
	return dir, nil
}

// uidFromManagerDN extracts uid= segment from LDAP manager DN.
func uidFromManagerDN(dn string) string {
	dn = strings.TrimSpace(dn)
	const prefix = "uid="
	for _, part := range strings.Split(dn, ",") {
		part = strings.TrimSpace(part)
		if len(part) > len(prefix) && strings.EqualFold(part[:len(prefix)], prefix) {
			rest := part[len(prefix):]
			if i := strings.IndexByte(rest, ','); i >= 0 {
				return rest[:i]
			}
			return rest
		}
	}
	return ""
}
