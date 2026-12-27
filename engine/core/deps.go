package core

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
)

// ServiceDeps extracts declared depends_on sibling service IDs from spec_json.
func ServiceDeps(sv Service) []string {
	switch sv.Kind {
	case "app":
		var sp AppSpec
		if err := json.Unmarshal([]byte(sv.SpecJSON), &sp); err != nil && sv.SpecJSON != "" {
			slog.Warn("failed to parse app spec_json for dependencies", "service_id", sv.ID, "err", err)
		}
		return sp.DependsOn
	case "compose":
		var sp ComposeSpec
		if err := json.Unmarshal([]byte(sv.SpecJSON), &sp); err != nil && sv.SpecJSON != "" {
			slog.Warn("failed to parse compose spec_json for dependencies", "service_id", sv.ID, "err", err)
		}
		return sp.DependsOn
	default:
		return nil
	}
}

// SortDeps orders services topologically so databases and dependencies boot before dependents.
// Rejects circular depends_on graphs with a clear error.
func SortDeps(svcs []Service) ([]Service, error) {
	byID := make(map[string]Service, len(svcs))
	for _, s := range svcs {
		byID[s.ID] = s
	}
	// Deterministic base order: databases first, then by name.
	ordered := make([]Service, len(svcs))
	copy(ordered, svcs)
	sort.Slice(ordered, func(i, j int) bool {
		di := ordered[i].Kind == "database"
		dj := ordered[j].Kind == "database"
		if di != dj {
			return di
		}
		if ordered[i].Name != ordered[j].Name {
			return ordered[i].Name < ordered[j].Name
		}
		return ordered[i].ID < ordered[j].ID
	})

	state := make(map[string]int, len(svcs)) // 0=unvisited, 1=visiting, 2=done
	out := make([]Service, 0, len(svcs))
	var visit func(id string) error
	visit = func(id string) error {
		if state[id] == 2 {
			return nil
		}
		if state[id] == 1 {
			return fmt.Errorf("circular depends_on detected involving service %s", id)
		}
		sv, ok := byID[id]
		if !ok {
			return nil
		}
		state[id] = 1
		for _, depID := range ServiceDeps(sv) {
			if _, exists := byID[depID]; exists {
				if err := visit(depID); err != nil {
					return err
				}
			}
		}
		state[id] = 2
		out = append(out, sv)
		return nil
	}
	for _, s := range ordered {
		if err := visit(s.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}
