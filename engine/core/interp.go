package core

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Sibling describes a service in the same project exposed to env interpolation.
type Sibling struct {
	Name string
	Host string
	Port int
	URL  string
}

var (
	sharedRefRe  = regexp.MustCompile(`\{\{shared\.([A-Za-z_][A-Za-z0-9_]*)\}\}`)
	serviceRefRe = regexp.MustCompile(`\{\{service\.([A-Za-z0-9][A-Za-z0-9_-]*)\.(HOST|PORT|URL)\}\}`)
	anyRefRe     = regexp.MustCompile(`\{\{(shared\.[A-Za-z_][A-Za-z0-9_]*|service\.[A-Za-z0-9][A-Za-z0-9_-]*\.(?:HOST|PORT|URL))\}\}`)
)

// Interpolate resolves {{shared.KEY}} and {{service.<name>.HOST|PORT|URL}} across
// service and shared environment maps. It fails on missing keys or circular references
// and never includes secret values in error messages.
func Interpolate(svcEnv, shared map[string]string, siblings map[string]Sibling) (map[string]string, error) {
	out := make(map[string]string, len(svcEnv))
	resolvedShared := make(map[string]string, len(shared))
	state := make(map[string]int) // 0=unvisited, 1=visiting, 2=done

	var resolveShared func(key string) (string, error)
	var resolveExpr func(raw string, scope string) (string, error)

	resolveShared = func(key string) (string, error) {
		node := "shared." + key
		if state[node] == 1 {
			return "", fmt.Errorf("circular env reference detected involving %s", node)
		}
		if state[node] == 2 {
			return resolvedShared[key], nil
		}
		val, ok := shared[key]
		if !ok {
			return "", fmt.Errorf("missing shared env variable %q", key)
		}
		state[node] = 1
		res, err := resolveExpr(val, node)
		if err != nil {
			return "", err
		}
		state[node] = 2
		resolvedShared[key] = res
		return res, nil
	}

	resolveExpr = func(raw string, scope string) (string, error) {
		var firstErr error
		outStr := anyRefRe.ReplaceAllStringFunc(raw, func(tok string) string {
			if firstErr != nil {
				return tok
			}
			if m := sharedRefRe.FindStringSubmatch(tok); len(m) == 2 {
				val, err := resolveShared(m[1])
				if err != nil {
					firstErr = fmt.Errorf("%s: %w", scope, err)
					return tok
				}
				return val
			}
			if m := serviceRefRe.FindStringSubmatch(tok); len(m) == 3 {
				name, field := m[1], m[2]
				sib, ok := siblings[strings.ToLower(name)]
				if !ok {
					firstErr = fmt.Errorf("%s: unknown sibling service %q", scope, name)
					return tok
				}
				switch field {
				case "HOST":
					if sib.Host == "" {
						return sib.Name
					}
					return sib.Host
				case "PORT":
					return strconv.Itoa(sib.Port)
				case "URL":
					if sib.URL != "" {
						return sib.URL
					}
					host := sib.Host
					if host == "" {
						host = sib.Name
					}
					if sib.Port > 0 {
						return fmt.Sprintf("http://%s:%d", host, sib.Port)
					}
					return "http://" + host
				}
			}
			return tok
		})
		if firstErr != nil {
			return "", firstErr
		}
		return outStr, nil
	}

	// Pre-resolve shared vars so cycles inside shared vars are caught deterministically.
	for k := range shared {
		if _, err := resolveShared(k); err != nil {
			return nil, err
		}
	}
	for k, v := range svcEnv {
		res, err := resolveExpr(v, "env."+k)
		if err != nil {
			return nil, err
		}
		out[k] = res
	}
	return out, nil
}
