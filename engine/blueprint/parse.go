package blueprint

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// DomainSpec declares a domain attachment inside an external compose blueprint.
type DomainSpec struct {
	Hostname string `json:"hostname" yaml:"hostname"`
	Port     int    `json:"port" yaml:"port"`
	HTTPS    *bool  `json:"https,omitempty" yaml:"https,omitempty"`
}

// EnvSpec declares an environment variable inside an external compose blueprint.
type EnvSpec struct {
	Key       string `json:"key" yaml:"key"`
	Value     string `json:"value" yaml:"value"`
	Encrypted *bool  `json:"encrypted,omitempty" yaml:"encrypted,omitempty"`
	BuildArg  bool   `json:"build_arg,omitempty" yaml:"build_arg,omitempty"`
}

// Blueprint is a stateless external JSON or YAML compose blueprint.
type Blueprint struct {
	Name        string       `json:"name" yaml:"name"`
	Project     string       `json:"project,omitempty" yaml:"project,omitempty"`
	Environment string       `json:"environment,omitempty" yaml:"environment,omitempty"`
	ComposeYAML string       `json:"compose_yaml" yaml:"compose_yaml"`
	Envs        []EnvSpec    `json:"envs,omitempty" yaml:"envs,omitempty"`
	Domains     []DomainSpec `json:"domains,omitempty" yaml:"domains,omitempty"`
	Variables   map[string]string `json:"variables,omitempty" yaml:"variables,omitempty"`
}

const (
	maxYAMLBytes = 1 << 20 // 1 MiB
	maxYAMLDepth = 20
	maxYAMLNodes = 2000
)

func checkYAMLNode(n *yaml.Node, depth int, count *int) error {
	if n == nil {
		return nil
	}
	if depth > maxYAMLDepth {
		return fmt.Errorf("yaml exceeds max nesting depth (%d)", maxYAMLDepth)
	}
	*count++
	if *count > maxYAMLNodes {
		return fmt.Errorf("yaml exceeds max node count (%d)", maxYAMLNodes)
	}
	if n.Kind == yaml.AliasNode {
		return errors.New("yaml alias nodes are forbidden")
	}
	for _, c := range n.Content {
		if err := checkYAMLNode(c, depth+1, count); err != nil {
			return err
		}
	}
	return nil
}

func safeUnmarshalYAML(raw []byte, out any) error {
	if len(raw) > maxYAMLBytes {
		return fmt.Errorf("yaml exceeds max size (%d bytes)", maxYAMLBytes)
	}
	var root yaml.Node
	if err := yaml.Unmarshal(raw, &root); err != nil {
		return err
	}
	count := 0
	if err := checkYAMLNode(&root, 0, &count); err != nil {
		return err
	}
	return root.Decode(out)
}

// Parse accepts either JSON or YAML compose blueprint payloads.
func Parse(raw []byte) (*Blueprint, error) {
	if len(raw) > maxYAMLBytes {
		return nil, fmt.Errorf("blueprint exceeds max size (%d bytes)", maxYAMLBytes)
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, errors.New("empty blueprint")
	}
	var bp Blueprint
	if strings.HasPrefix(trimmed, "{") {
		if err := json.Unmarshal([]byte(trimmed), &bp); err != nil {
			return nil, fmt.Errorf("parse blueprint json: %w", err)
		}
	} else {
		if err := safeUnmarshalYAML([]byte(trimmed), &bp); err != nil {
			return nil, fmt.Errorf("parse blueprint yaml: %w", err)
		}
	}
	if strings.TrimSpace(bp.Name) == "" {
		return nil, errors.New("blueprint name is required")
	}
	if strings.TrimSpace(bp.ComposeYAML) == "" {
		return nil, errors.New("blueprint compose_yaml is required")
	}
	if err := ValidateComposeYAML(bp.ComposeYAML); err != nil {
		return nil, err
	}
	if bp.Environment == "" {
		bp.Environment = "prod"
	}
	return &bp, nil
}

// ValidateComposeYAML enforces a strict structural security policy on Compose YAML,
// rejecting privileged containers, host namespaces, added Linux capabilities, devices,
// custom security_opt, arbitrary host bind mounts, env_file, inline build, and extends.
func ValidateComposeYAML(raw string) error {
	var doc map[string]any
	if err := safeUnmarshalYAML([]byte(raw), &doc); err != nil {
		return fmt.Errorf("invalid compose yaml: %w", err)
	}
	if doc == nil {
		return errors.New("compose yaml is empty")
	}
	if _, hasExt := doc["extends"]; hasExt {
		return errors.New("compose policy violation: top-level extends is forbidden")
	}
	rawServices, ok := doc["services"]
	if !ok {
		return nil
	}
	svcs, ok := rawServices.(map[string]any)
	if !ok {
		return errors.New("compose services must be a mapping")
	}
	for name, val := range svcs {
		svc, ok := val.(map[string]any)
		if !ok {
			continue
		}
		if priv, ok := svc["privileged"].(bool); ok && priv {
			return fmt.Errorf("compose policy violation in %q: privileged containers are forbidden", name)
		}
		for _, ns := range []string{"network_mode", "pid", "ipc", "uts", "cgroup", "userns_mode"} {
			if s, ok := svc[ns].(string); ok {
				lv := strings.ToLower(strings.TrimSpace(s))
				if lv == "host" || strings.HasPrefix(lv, "container:") {
					return fmt.Errorf("compose policy violation in %q: %s=%q is forbidden", name, ns, s)
				}
			}
		}
		for _, banned := range []string{"cap_add", "devices", "device_cgroup_rules", "security_opt", "env_file", "build", "extends"} {
			if v, exists := svc[banned]; exists && v != nil {
				return fmt.Errorf("compose policy violation in %q: directive %q is forbidden", name, banned)
			}
		}
		if vols, ok := svc["volumes"].([]any); ok {
			for _, vol := range vols {
				switch vt := vol.(type) {
				case string:
					parts := strings.SplitN(vt, ":", 2)
					if len(parts) == 2 {
						src := strings.TrimSpace(parts[0])
						if strings.HasPrefix(src, "/") || strings.HasPrefix(src, ".") || strings.HasPrefix(src, "~") || strings.Contains(src, "docker.sock") {
							return fmt.Errorf("compose policy violation in %q: host bind mount %q is forbidden", name, src)
						}
					}
				case map[string]any:
					if t, _ := vt["type"].(string); strings.EqualFold(strings.TrimSpace(t), "bind") {
						return fmt.Errorf("compose policy violation in %q: bind volume mounts are forbidden", name)
					}
					if src, _ := vt["source"].(string); strings.HasPrefix(strings.TrimSpace(src), "/") || strings.Contains(src, "docker.sock") {
						return fmt.Errorf("compose policy violation in %q: host bind source %q is forbidden", name, src)
					}
				}
			}
		}
	}
	return nil
}
