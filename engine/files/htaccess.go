package files

import (
	"encoding/json"
	"fmt"
	"regexp"
)

var validServiceIDRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// SyncHtaccess writes a real .htaccess file inside the service's sandboxed mounts dir.
func (s *Sandbox) SyncHtaccess(serviceID, rawCfg string) error {
	if !validServiceIDRe.MatchString(serviceID) {
		return fmt.Errorf("%w: invalid service id %q", ErrTraversal, serviceID)
	}
	content := rawCfg
	var p struct {
		Content string `json:"content"`
	}
	if json.Unmarshal([]byte(rawCfg), &p) == nil && p.Content != "" {
		content = p.Content
	}
	return s.Write("mounts", serviceID+"/.htaccess", content, "0644")
}
