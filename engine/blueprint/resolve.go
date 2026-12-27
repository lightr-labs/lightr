package blueprint

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
)

const alphaNum = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

var (
	tokenRe       = regexp.MustCompile(`\$\{(LIGHTR_PASSWORD_(\d+)|LIGHTR_HEX_(\d+)|LIGHTR_BASE64_(\d+)|LIGHTR_DOMAIN|LIGHTR_EMAIL)\}`)
	secretTokenRe = regexp.MustCompile(`\$\{LIGHTR_(PASSWORD|HEX|BASE64)_(\d+)\}`)
	rfc1123HostRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
)

// Options supplies external context for template token resolution.
type Options struct {
	Domain string
	Email  string
}

// ResolvedEnv holds a resolved variable and its masked preview representation.
type ResolvedEnv struct {
	Key       string `json:"key"`
	Value     string `json:"-"`
	Preview   string `json:"value"`
	Encrypted bool   `json:"encrypted"`
	BuildArg  bool   `json:"build_arg"`
}

// Plan is the resolved blueprint ready for preview or deployment.
type Plan struct {
	Name        string            `json:"name"`
	Project     string            `json:"project"`
	Environment string            `json:"environment"`
	Domain      string            `json:"domain,omitempty"`
	ComposeYAML string            `json:"-"`
	ComposeView string            `json:"compose_yaml"`
	Envs        []ResolvedEnv     `json:"envs"`
	Domains     []DomainSpec      `json:"domains"`
	Generated   map[string]string `json:"-"`
}

// Resolve replaces ${LIGHTR_PASSWORD_N}, ${LIGHTR_HEX_N}, ${LIGHTR_BASE64_N},
// ${LIGHTR_DOMAIN}, and ${LIGHTR_EMAIL} deterministically per token occurrence
// (identical tokens reuse the same generated value within one resolve call).
func Resolve(bp *Blueprint, opts Options) (*Plan, error) {
	if opts.Domain != "" {
		dom := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(opts.Domain), "."))
		if strings.ContainsAny(dom, "\r\n\x00'\"`\\$ ") || !rfc1123HostRe.MatchString(dom) {
			return nil, fmt.Errorf("invalid blueprint domain %q", opts.Domain)
		}
		opts.Domain = dom
	}
	if opts.Email != "" {
		em := strings.TrimSpace(opts.Email)
		if strings.ContainsAny(em, "\r\n\x00'\"`\\$ ") {
			return nil, fmt.Errorf("invalid blueprint email %q", opts.Email)
		}
		addr, err := mail.ParseAddress(em)
		if err != nil {
			return nil, fmt.Errorf("invalid blueprint email %q: %w", opts.Email, err)
		}
		opts.Email = addr.Address
	}
	generated := make(map[string]string)
	secretVals := make(map[string]struct{})

	lookup := func(tok string) (string, bool, error) {
		if v, ok := generated[tok]; ok {
			_, sec := secretVals[v]
			return v, sec, nil
		}
		m := tokenRe.FindStringSubmatch(tok)
		if len(m) == 0 {
			return tok, false, nil
		}
		switch {
		case m[1] == "LIGHTR_DOMAIN":
			generated[tok] = opts.Domain
			return opts.Domain, false, nil
		case m[1] == "LIGHTR_EMAIL":
			generated[tok] = opts.Email
			return opts.Email, false, nil
		case m[2] != "":
			n := clampLen(m[2], 24, 128)
			val, err := randAlphaNum(n)
			if err != nil {
				return "", true, err
			}
			generated[tok] = val
			secretVals[val] = struct{}{}
			return val, true, nil
		case m[3] != "":
			n := clampLen(m[3], 32, 256)
			val, err := randHex(n)
			if err != nil {
				return "", true, err
			}
			generated[tok] = val
			secretVals[val] = struct{}{}
			return val, true, nil
		case m[4] != "":
			n := clampLen(m[4], 32, 256)
			val, err := randBase64(n)
			if err != nil {
				return "", true, err
			}
			generated[tok] = val
			secretVals[val] = struct{}{}
			return val, true, nil
		default:
			return tok, false, nil
		}
	}

	sub := func(in string, mask bool) (string, error) {
		var firstErr error
		res := tokenRe.ReplaceAllStringFunc(in, func(tok string) string {
			if firstErr != nil {
				return tok
			}
			val, isSecret, err := lookup(tok)
			if err != nil {
				firstErr = err
				return tok
			}
			if mask && isSecret {
				return "••••••••"
			}
			return val
		})
		return res, firstErr
	}

	composeReal, err := sub(bp.ComposeYAML, false)
	if err != nil {
		return nil, err
	}
	composeView, err := sub(bp.ComposeYAML, true)
	if err != nil {
		return nil, err
	}

	envs := make([]ResolvedEnv, 0, len(bp.Envs))
	for _, e := range bp.Envs {
		enc := true
		if e.Encrypted != nil {
			enc = *e.Encrypted
		}
		realVal, err := sub(e.Value, false)
		if err != nil {
			return nil, err
		}
		prevVal, err := sub(e.Value, true)
		if err != nil {
			return nil, err
		}
		if enc {
			prevVal = "••••••••"
		}
		envs = append(envs, ResolvedEnv{Key: strings.TrimSpace(e.Key), Value: realVal, Preview: prevVal, Encrypted: enc, BuildArg: e.BuildArg})
	}

	doms := make([]DomainSpec, 0, len(bp.Domains))
	for _, d := range bp.Domains {
		if secretTokenRe.MatchString(d.Hostname) {
			return nil, fmt.Errorf("blueprint domain %q must not contain secret template tokens", d.Hostname)
		}
		h, err := sub(d.Hostname, false)
		if err != nil {
			return nil, err
		}
		doms = append(doms, DomainSpec{Hostname: strings.ToLower(strings.TrimSpace(h)), Port: d.Port, HTTPS: d.HTTPS})
	}

	proj := bp.Project
	if proj == "" {
		proj = bp.Name
	}
	return &Plan{
		Name:        bp.Name,
		Project:     proj,
		Environment: bp.Environment,
		Domain:      opts.Domain,
		ComposeYAML: composeReal,
		ComposeView: composeView,
		Envs:        envs,
		Domains:     doms,
		Generated:   generated,
	}, nil
}

func clampLen(raw string, def, maxN int) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return def
	}
	if n > maxN {
		return maxN
	}
	return n
}

func randAlphaNum(n int) (string, error) {
	b := make([]byte, n)
	maxIdx := big.NewInt(int64(len(alphaNum)))
	for i := range b {
		v, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			return "", fmt.Errorf("rand password: %w", err)
		}
		b[i] = alphaNum[v.Int64()]
	}
	return string(b), nil
}

func randHex(n int) (string, error) {
	raw := make([]byte, (n+1)/2)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("rand hex: %w", err)
	}
	return hex.EncodeToString(raw)[:n], nil
}

func randBase64(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("rand base64: %w", err)
	}
	return base64.StdEncoding.EncodeToString(raw)[:n], nil
}
