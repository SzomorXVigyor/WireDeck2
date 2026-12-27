package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"wiredeck/pkg/valkey"
)

type LegalConfig struct {
	PrivacyPolicyURL  string `json:"privacyPolicyUrl,omitempty"`
	TermsOfServiceURL string `json:"termsOfServiceUrl,omitempty"`
	InlineView        bool   `json:"inlineView,omitempty"`
}

type LegalDocument struct {
	Doc         string    `json:"doc"`
	Title       string    `json:"title"`
	Content     string    `json:"content"`
	ContentType string    `json:"contentType"`
	SourceURL   string    `json:"sourceUrl"`
	FetchedAt   time.Time `json:"fetchedAt"`
}

// LegalConfig returns the configured external legal document URLs (empty strings if unset).
func (s *IAMService) LegalConfig() LegalConfig {
	return LegalConfig{
		PrivacyPolicyURL:  s.cfg.PrivacyPolicyURL,
		TermsOfServiceURL: s.cfg.TermsOfServiceURL,
		InlineView:        s.cfg.LegalDocsInlineView && s.RequiresLegalAcceptance(),
	}
}

// RequiresLegalAcceptance reports whether at least one legal document URL is configured.
func (s *IAMService) RequiresLegalAcceptance() bool {
	return s.cfg.PrivacyPolicyURL != "" || s.cfg.TermsOfServiceURL != ""
}

const maxLegalDocBytes = 1 << 20 // 1 MiB safety cap

// FetchLegalDocument downloads the configured remote legal document ("privacy" or "terms")
// for same-domain styled rendering when LegalDocsInlineView is enabled.
func (s *IAMService) FetchLegalDocument(ctx context.Context, doc string) (*LegalDocument, error) {
	if !s.cfg.LegalDocsInlineView {
		return nil, ErrNotFound
	}
	var targetURL, title string
	switch doc {
	case "privacy":
		targetURL = s.cfg.PrivacyPolicyURL
		title = "Privacy Policy"
	case "terms":
		targetURL = s.cfg.TermsOfServiceURL
		title = "Terms of Service"
	default:
		return nil, ErrNotFound
	}
	if targetURL == "" {
		return nil, ErrNotFound
	}

	if s.vk != nil {
		if cached, ok, err := valkey.GetJSON[LegalDocument](ctx, s.vk, valkey.KeyLegalDocCache(doc)); err == nil && ok && cached.SourceURL == targetURL {
			return &cached, nil
		}
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build legal document request: %w", err)
	}
	req.Header.Set("Accept", "text/plain, text/markdown, text/*;q=0.9, */*;q=0.5")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch legal document: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("remote legal document returned HTTP %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxLegalDocBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read legal document body: %w", err)
	}
	if len(raw) > maxLegalDocBytes {
		return nil, fmt.Errorf("remote legal document exceeds maximum allowed size (%d bytes)", maxLegalDocBytes)
	}

	ct := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if ct == "" {
		ct = "text/plain; charset=utf-8"
	}

	out := &LegalDocument{
		Doc:         doc,
		Title:       title,
		Content:     strings.ReplaceAll(string(raw), "\r\n", "\n"),
		ContentType: ct,
		SourceURL:   targetURL,
		FetchedAt:   time.Now().UTC(),
	}
	if s.vk != nil {
		_ = s.vk.SetJSON(ctx, valkey.KeyLegalDocCache(doc), out, valkey.TTLLegalDocCache)
	}
	return out, nil
}

func sanitizeExternalURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	return u.String()
}
