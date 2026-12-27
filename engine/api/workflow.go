package api

import (
	"fmt"
	"net/http"
	"strings"

	"engine/caddy"
)

// GenerateWorkflow returns a ready-to-paste GitHub Actions YAML workflow using only
// GitHub Actions secrets and placeholders (zero hardcoded hosts, URLs, or plaintext secrets).
func GenerateWorkflow(mode, serviceName string) (string, error) {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" {
		m = "registry"
	}
	slug := caddy.Slugify(serviceName)
	switch m {
	case "registry":
		return fmt.Sprintf(`name: Deploy %s

on:
  push:
    branches: ["main"]

permissions:
  contents: read
  packages: write

jobs:
  build-and-deploy:
    runs-on: ubuntu-latest
    steps:
      - name: Checkout source
        uses: actions/checkout@v4

      - name: Set up Docker Buildx
        uses: docker/setup-buildx-action@v3

      - name: Log in to GHCR
        uses: docker/login-action@v3
        with:
          registry: ghcr.io
          username: ${{ github.actor }}
          password: ${{ secrets.GITHUB_TOKEN }}

      - name: Build and push immutable image
        uses: docker/build-push-action@v6
        with:
          context: .
          push: true
          tags: ghcr.io/${{ github.repository }}:${{ github.sha }}
          cache-from: type=gha
          cache-to: type=gha,mode=max

      - name: Verify backend release gate
        run: |
          if [ -n "${{ secrets.LIGHTR_RELEASE_CHECK_URL }}" ]; then
            ALLOWED="$(curl -sfSL -H "Authorization: Bearer ${{ secrets.LIGHTR_RELEASE_TOKEN }}" "${{ secrets.LIGHTR_RELEASE_CHECK_URL }}?frontend_version=${{ github.ref_name }}" | grep -o '"allowed":true' || true)"
            if [ -z "$ALLOWED" ]; then
              echo "release blocked by backend release gate"
              exit 1
            fi
          fi

      - name: Trigger lightr deploy
        run: |
          curl -sfSL -X POST \
            -H "Content-Type: application/json" \
            -d '{"image":"ghcr.io/${{ github.repository }}:${{ github.sha }}","commit_sha":"${{ github.sha }}"}' \
            "${{ secrets.LIGHTR_HOOK_URL }}"
`, slug), nil
	case "direct":
		return fmt.Sprintf(`name: Deploy %s (Direct Artifact)

on:
  push:
    branches: ["main"]

permissions:
  contents: read

jobs:
  build-and-upload:
    runs-on: ubuntu-latest
    steps:
      - name: Checkout source
        uses: actions/checkout@v4

      - name: Set up Docker Buildx
        uses: docker/setup-buildx-action@v3

      - name: Build image on runner
        uses: docker/build-push-action@v6
        with:
          context: .
          load: true
          tags: ci-%s:${{ github.sha }}
          cache-from: type=gha
          cache-to: type=gha,mode=max

      - name: Stream artifact to lightr
        run: |
          docker save "ci-%s:${{ github.sha }}" | gzip -c | \
          curl -sfSL -X POST \
            -H "Content-Type: application/gzip" \
            -H "X-Commit-SHA: ${{ github.sha }}" \
            --data-binary @- \
            "${{ secrets.LIGHTR_HOOK_URL }}/upload"
`, slug, slug, slug), nil
	default:
		return "", fmt.Errorf("unsupported workflow mode %q (allowed: registry, direct)", mode)
	}
}

func (s *Server) serviceWorkflow(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	yml, err := GenerateWorkflow(r.URL.Query().Get("mode"), sv.Name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/x-yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(yml))
}
