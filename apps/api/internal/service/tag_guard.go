package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"api/internal/biz"

	"github.com/labstack/echo/v5"
)

const maxManifestBytes int64 = 16 << 20

var (
	digestReferencePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+.-]*:[A-Za-z0-9=_-]+$`)
	sha256DigestPattern    = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	ociRepositoryPattern   = regexp.MustCompile(`^[a-z0-9]+(?:[._-][a-z0-9]+)*(?:/[a-z0-9]+(?:[._-][a-z0-9]+)*)*$`)
	ociTagPattern          = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
)

var hopByHopHeaders = map[string]struct{}{
	"Connection":          {},
	"Proxy-Connection":    {},
	"Keep-Alive":          {},
	"Te":                  {},
	"Trailer":             {},
	"Transfer-Encoding":   {},
	"Upgrade":             {},
	"Proxy-Authenticate":  {},
	"Proxy-Authorization": {},
}

type TagGuardService struct {
	policy   *biz.RegistryPolicyBiz
	tokens   *biz.TokenIssuer
	audit    *biz.AuditUsecase
	upstream string
	realm    string
	client   *http.Client
	locks    *tagLocker
}

func NewTagGuardService(
	policy *biz.RegistryPolicyBiz,
	tokens *biz.TokenIssuer,
	audit *biz.AuditUsecase,
	upstream biz.RegistryUpstreamURL,
	realm biz.RegistryAuthRealm,
) *TagGuardService {
	return &TagGuardService{
		policy:   policy,
		tokens:   tokens,
		audit:    audit,
		upstream: strings.TrimRight(string(upstream), "/"),
		realm:    string(realm),
		client:   &http.Client{Timeout: 30 * time.Second},
		locks:    newTagLocker(),
	}
}

// PutManifest is a raw OCI Distribution endpoint. It must never use the
// API envelope because Docker clients expect registry-native
// status codes, headers and error bodies.
func (s *TagGuardService) PutManifest(ctx *echo.Context) error {
	policy, leave, err := s.policy.EnterManifestPut(ctx.Request().Context())
	if err != nil {
		return s.writeRegistryError(ctx, http.StatusServiceUnavailable, "DENIED",
			"registry policy is temporarily unavailable", nil)
	}
	defer leave()

	repo := ctx.Param("name")
	reference := ctx.Param("reference")
	if !ociRepositoryPattern.MatchString(repo) || reference == "" {
		return s.writeRegistryError(ctx, http.StatusBadRequest, "NAME_INVALID",
			"invalid repository or manifest reference", nil)
	}

	if !policy.PreventTagOverwrite {
		return s.proxyPut(ctx, repo, reference, ctx.Request().Body, ctx.Request().ContentLength)
	}

	isDigestRef := digestReferencePattern.MatchString(reference)
	if isDigestRef && !sha256DigestPattern.MatchString(reference) {
		return s.writeRegistryError(ctx, http.StatusBadRequest, "DIGEST_INVALID",
			"invalid manifest digest", nil)
	}

	targetTags := append([]string(nil), ctx.Request().URL.Query()["tag"]...)
	if !isDigestRef {
		targetTags = append(targetTags, reference)
	}
	for _, tag := range targetTags {
		if !ociTagPattern.MatchString(tag) {
			return s.writeRegistryError(ctx, http.StatusBadRequest, "TAG_INVALID", "invalid manifest tag", nil)
		}
	}
	protectedTags := make([]string, 0, len(targetTags))
	for _, tag := range targetTags {
		if !policy.IsOverwriteExcluded(tag) {
			protectedTags = append(protectedTags, tag)
		}
	}
	if len(protectedTags) == 0 {
		return s.proxyPut(ctx, repo, reference, ctx.Request().Body, ctx.Request().ContentLength)
	}

	rawToken, ok := biz.ParseBearerToken(ctx.Request().Header.Get("Authorization"))
	if !ok {
		return s.writeAuthError(ctx, repo, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
	}
	actor, err := s.tokens.VerifyRegistryAccess(rawToken, repo, "push")
	if err != nil {
		if errors.Is(err, biz.ErrRegistryAccessDenied) {
			return s.writeAuthError(ctx, repo, http.StatusForbidden, "DENIED", "requested access to the resource is denied")
		}
		return s.writeAuthError(ctx, repo, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
	}

	body, err := io.ReadAll(io.LimitReader(ctx.Request().Body, maxManifestBytes+1))
	if err != nil {
		return s.writeRegistryError(ctx, http.StatusBadRequest, "MANIFEST_INVALID", "cannot read manifest", nil)
	}
	if int64(len(body)) > maxManifestBytes {
		return s.writeRegistryError(ctx, http.StatusRequestEntityTooLarge, "MANIFEST_INVALID", "manifest exceeds 16 MiB limit", nil)
	}

	sum := sha256.Sum256(body)
	computedDigest := "sha256:" + hex.EncodeToString(sum[:])
	if isDigestRef && computedDigest != reference {
		return s.writeRegistryError(ctx, http.StatusBadRequest, "DIGEST_INVALID",
			"provided digest did not match uploaded content", nil)
	}
	attemptedDigest := computedDigest

	lockKeys := make([]string, 0, len(protectedTags))
	for _, tag := range protectedTags {
		lockKeys = append(lockKeys, repo+"\x00"+tag)
	}
	unlock := s.locks.lockMany(lockKeys)
	defer unlock()

	for _, tag := range uniqueSorted(protectedTags) {
		currentDigest, status, retryAfter, err := s.currentTagDigest(ctx, repo, tag)
		if err != nil {
			if retryAfter != "" {
				ctx.Response().Header().Set("Retry-After", retryAfter)
			}
			return s.writeRegistryError(ctx, http.StatusServiceUnavailable, "DENIED",
				"cannot verify current tag state; overwrite protection failed closed", nil)
		}
		if status == http.StatusNotFound {
			continue
		}
		if currentDigest != attemptedDigest {
			s.audit.Write(ctx.Request().Context(), biz.AuditEntry{
				Actor:    actor,
				Action:   biz.ActionTagOverwriteDenied,
				Target:   repo + ":" + tag,
				Scope:    "repository:" + repo + ":push",
				ClientIP: ctx.RealIP(),
				Success:  false,
				Detail: map[string]any{
					"current_digest":   currentDigest,
					"attempted_digest": attemptedDigest,
					"media_type":       ctx.Request().Header.Get("Content-Type"),
				},
			})
			return s.writeRegistryError(ctx, http.StatusConflict, "DENIED",
				"tag is immutable and cannot be overwritten", map[string]any{
					"name":             repo,
					"tag":              tag,
					"current_digest":   currentDigest,
					"attempted_digest": attemptedDigest,
				})
		}
	}

	return s.proxyPut(ctx, repo, reference, io.NopCloser(bytes.NewReader(body)), int64(len(body)))
}

func (s *TagGuardService) currentTagDigest(ctx *echo.Context, repo, tag string) (string, int, string, error) {
	token, err := s.tokens.IssueRegistryToken("dockery-tag-guard", []biz.RegistryAccess{{
		Type: "repository", Name: repo, Actions: []string{"pull"},
	}})
	if err != nil {
		return "", 0, "", err
	}
	endpoint := s.upstream + "/v2/" + repo + "/manifests/" + url.PathEscape(tag)
	req, err := http.NewRequestWithContext(ctx.Request().Context(), http.MethodHead, endpoint, nil)
	if err != nil {
		return "", 0, "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", strings.Join([]string{
		"application/vnd.oci.image.manifest.v1+json",
		"application/vnd.oci.image.index.v1+json",
		"application/vnd.docker.distribution.manifest.v2+json",
		"application/vnd.docker.distribution.manifest.list.v2+json",
	}, ","))
	resp, err := s.client.Do(req)
	if err != nil {
		return "", 0, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", resp.StatusCode, "", nil
	}
	if resp.StatusCode != http.StatusOK {
		return "", resp.StatusCode, resp.Header.Get("Retry-After"), fmt.Errorf("tag HEAD status %d", resp.StatusCode)
	}
	digest := resp.Header.Get("Docker-Content-Digest")
	if digest == "" || !digestReferencePattern.MatchString(digest) {
		return "", resp.StatusCode, "", fmt.Errorf("tag HEAD returned invalid digest")
	}
	return digest, resp.StatusCode, "", nil
}

func (s *TagGuardService) proxyPut(ctx *echo.Context, repo, reference string, body io.ReadCloser, contentLength int64) error {
	endpoint := s.upstream + "/v2/" + repo + "/manifests/" + url.PathEscape(reference)
	if rawQuery := ctx.Request().URL.RawQuery; rawQuery != "" {
		endpoint += "?" + rawQuery
	}
	req, err := http.NewRequestWithContext(ctx.Request().Context(), http.MethodPut, endpoint, body)
	if err != nil {
		return s.writeRegistryError(ctx, http.StatusBadGateway, "DENIED", "cannot proxy manifest", nil)
	}
	req.ContentLength = contentLength
	req.Host = ctx.Request().Host
	copyHTTPHeaders(req.Header, ctx.Request().Header)

	resp, err := s.client.Do(req)
	if err != nil {
		return s.writeRegistryError(ctx, http.StatusBadGateway, "DENIED", "upstream registry unavailable", nil)
	}
	defer resp.Body.Close()
	copyHTTPHeaders(ctx.Response().Header(), resp.Header)
	ctx.Response().Header().Set("Docker-Distribution-Api-Version", "registry/2.0")
	ctx.Response().WriteHeader(resp.StatusCode)
	_, copyErr := io.Copy(ctx.Response(), resp.Body)
	return copyErr
}

type registryErrorResponse struct {
	Errors []registryErrorItem `json:"errors"`
}

type registryErrorItem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Detail  any    `json:"detail,omitempty"`
}

func (s *TagGuardService) writeRegistryError(
	ctx *echo.Context,
	status int,
	code, message string,
	detail any,
) error {
	ctx.Response().Header().Set("Docker-Distribution-Api-Version", "registry/2.0")
	return ctx.JSON(status, registryErrorResponse{Errors: []registryErrorItem{{
		Code: code, Message: message, Detail: detail,
	}}})
}

func (s *TagGuardService) writeAuthError(ctx *echo.Context, repo string, status int, code, message string) error {
	if status == http.StatusUnauthorized {
		realm := s.realm
		if realm == "" {
			proto := ctx.Request().Header.Get("X-Forwarded-Proto")
			if proto == "" {
				proto = "http"
			}
			realm = proto + "://" + ctx.Request().Host + "/token"
		}
		ctx.Response().Header().Set("WWW-Authenticate", fmt.Sprintf(
			`Bearer realm=%q,service=%q,scope=%q`, realm, "dockery", "repository:"+repo+":pull,push"))
	}
	return s.writeRegistryError(ctx, status, code, message, nil)
}

func copyHTTPHeaders(dst, src http.Header) {
	for key := range dst {
		dst.Del(key)
	}
	for key, values := range src {
		if _, skip := hopByHopHeaders[http.CanonicalHeaderKey(key)]; skip {
			continue
		}
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}

type tagLockEntry struct {
	mu   sync.Mutex
	refs int
}

// tagLocker serializes check+put for the same repository/tag while allowing
// unrelated pushes to proceed concurrently.
type tagLocker struct {
	mu      sync.Mutex
	entries map[string]*tagLockEntry
}

func newTagLocker() *tagLocker {
	return &tagLocker{entries: make(map[string]*tagLockEntry)}
}

func (l *tagLocker) lockMany(keys []string) func() {
	keys = uniqueSorted(keys)
	entries := make([]*tagLockEntry, len(keys))

	l.mu.Lock()
	for i, key := range keys {
		entry := l.entries[key]
		if entry == nil {
			entry = &tagLockEntry{}
			l.entries[key] = entry
		}
		entry.refs++
		entries[i] = entry
	}
	l.mu.Unlock()

	for _, entry := range entries {
		entry.mu.Lock()
	}

	return func() {
		for i := len(entries) - 1; i >= 0; i-- {
			entries[i].mu.Unlock()
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		for i, key := range keys {
			entries[i].refs--
			if entries[i].refs == 0 {
				delete(l.entries, key)
			}
		}
	}
}

func uniqueSorted(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}
