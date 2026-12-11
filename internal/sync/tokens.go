package sync

import (
	"context"
	"fmt"
	"strings"
)

// RemoteTokens counts the remote project files under each path_map token.
func (s *Syncer) RemoteTokens(ctx context.Context) (map[string]int, error) {
	objects, err := s.storage.List(ctx, "projects/")
	if err != nil {
		return nil, fmt.Errorf("failed to list remote objects: %w", err)
	}
	counts := make(map[string]int)
	for _, obj := range objects {
		if !strings.HasSuffix(obj.Key, ".age") {
			continue
		}
		if token, ok := KeyToken(obj.Key); ok {
			counts[token]++
		}
	}
	return counts, nil
}
