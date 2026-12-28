package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"wiredeck/services/core-iam/internal/service"
)

const refreshCookieName = "wd2_refresh"

func (opts PublicRouterOptions) makeRefreshCookie(raw string, expires time.Time) http.Cookie {
	return http.Cookie{
		Name:     refreshCookieName,
		Value:    raw,
		Path:     "/api/v1/iam/auth",
		HttpOnly: true,
		Secure:   opts.CookieSecure,
		SameSite: http.SameSiteStrictMode,
		Expires:  expires,
	}
}

func (opts PublicRouterOptions) clearRefreshCookie() http.Cookie {
	return http.Cookie{
		Name:     refreshCookieName,
		Value:    "",
		Path:     "/api/v1/iam/auth",
		HttpOnly: true,
		Secure:   opts.CookieSecure,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	}
}

// registerAuthRoutes adds the public routes: login, session refresh, invite and password flows, legal documents.
func registerAuthRoutes(humaAPI huma.API, svc *service.IAMService, opts PublicRouterOptions) {
	type LoginInput struct {
		Body struct {
			Email    string `json:"email" format:"email" required:"true"`
			Password string `json:"password" minLength:"1" required:"true"`
		}
	}
	type AuthResponse struct {
		SetCookie http.Cookie `header:"Set-Cookie"`
		Body      struct {
			AccessToken string    `json:"accessToken"`
			ExpiresAt   time.Time `json:"expiresAt"`
			User        UserDTO   `json:"user"`
		}
	}

	huma.Register(humaAPI, huma.Operation{
		OperationID: "authLogin",
		Method:      http.MethodPost,
		Path:        "/api/v1/iam/auth/login",
		Summary:     "Authenticate with email and password",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *LoginInput) (*AuthResponse, error) {
		res, err := svc.Login(ctx, in.Body.Email, in.Body.Password)
		if err != nil {
			return nil, mapError(err)
		}
		out := &AuthResponse{SetCookie: opts.makeRefreshCookie(res.RefreshToken, res.RefreshExpiresAt)}
		out.Body.AccessToken = res.AccessToken
		out.Body.ExpiresAt = res.AccessExpiresAt
		out.Body.User = toUserDTO(res.User)
		return out, nil
	})

	type RefreshInput struct {
		RefreshCookie http.Cookie `cookie:"wd2_refresh"`
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID: "authRefresh",
		Method:      http.MethodPost,
		Path:        "/api/v1/iam/auth/refresh",
		Summary:     "Rotate HttpOnly refresh cookie and issue a new RS256 access token",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *RefreshInput) (*AuthResponse, error) {
		res, err := svc.Refresh(ctx, in.RefreshCookie.Value)
		if err != nil {
			mapped := mapError(err)
			if in.RefreshCookie.Value != "" && (errors.Is(err, service.ErrInvalidToken) || errors.Is(err, service.ErrUserDisabled)) {
				cleared := opts.clearRefreshCookie()
				return nil, huma.ErrorWithHeaders(mapped, http.Header{
					"Set-Cookie": {cleared.String()},
				})
			}
			return nil, mapped
		}
		out := &AuthResponse{SetCookie: opts.makeRefreshCookie(res.RefreshToken, res.RefreshExpiresAt)}
		out.Body.AccessToken = res.AccessToken
		out.Body.ExpiresAt = res.AccessExpiresAt
		out.Body.User = toUserDTO(res.User)
		return out, nil
	})

	type LogoutInput struct {
		RefreshCookie http.Cookie `cookie:"wd2_refresh"`
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID:   "authLogout",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/auth/logout",
		Summary:       "Revoke current refresh token and clear cookie",
		Tags:          []string{"Auth"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *LogoutInput) (*LogoutOutput, error) {
		_ = svc.Logout(ctx, in.RefreshCookie.Value)
		return &LogoutOutput{SetCookie: opts.clearRefreshCookie()}, nil
	})

	type VerifyTokenInput struct {
		Body struct {
			Token string `json:"token" required:"true"`
			Type  string `json:"type" enum:"INVITE,PASSWORD_RESET" required:"true"`
		}
	}
	type VerifyTokenOutput struct {
		Body struct {
			Valid  bool   `json:"valid"`
			Reason string `json:"reason,omitempty"`
			Email  string `json:"email,omitempty"`
		}
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID: "authVerifyToken",
		Method:      http.MethodPost,
		Path:        "/api/v1/iam/auth/verify-token",
		Summary:     "Check whether an account activation or password reset link token is valid before showing the password form",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *VerifyTokenInput) (*VerifyTokenOutput, error) {
		res := svc.VerifyUserToken(ctx, in.Body.Token, in.Body.Type)
		out := &VerifyTokenOutput{}
		out.Body.Valid = res.Valid
		out.Body.Reason = res.Reason
		out.Body.Email = res.Email
		return out, nil
	})

	type PublicConfigOutput struct {
		Body service.PublicConfig
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID: "getPublicConfig",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/public-config",
		Summary:     "Return public login/support configuration such as support email",
		Tags:        []string{"Auth"},
	}, func(_ context.Context, _ *struct{}) (*PublicConfigOutput, error) {
		return &PublicConfigOutput{Body: svc.PublicConfig()}, nil
	})

	type LegalOutput struct {
		Body service.LegalConfig
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID: "getLegalLinks",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/legal",
		Summary:     "Return configured external Privacy Policy and Terms of Service URLs",
		Tags:        []string{"Auth"},
	}, func(_ context.Context, _ *struct{}) (*LegalOutput, error) {
		return &LegalOutput{Body: svc.LegalConfig()}, nil
	})

	type LegalDocInput struct {
		Doc string `path:"doc" enum:"privacy,terms"`
	}
	type LegalDocOutput struct {
		Body service.LegalDocument
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID: "getLegalDocument",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/legal/{doc}",
		Summary:     "Fetch configured remote legal document content for same-domain styled rendering",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *LegalDocInput) (*LegalDocOutput, error) {
		doc, err := svc.FetchLegalDocument(ctx, in.Doc)
		if err != nil {
			if errors.Is(err, service.ErrNotFound) {
				return nil, huma.Error404NotFound("legal document not available")
			}
			return nil, huma.Error502BadGateway(err.Error())
		}
		return &LegalDocOutput{Body: *doc}, nil
	})

	type AcceptInviteInput struct {
		Body struct {
			Token         string `json:"token" minLength:"16" required:"true"`
			Password      string `json:"password" minLength:"8" maxLength:"128" required:"true"`
			AcceptedLegal bool   `json:"acceptedLegal,omitempty"`
		}
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID:   "authAcceptInvite",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/auth/accept-invite",
		Summary:       "Activate an invited user account and set initial password",
		Tags:          []string{"Auth"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *AcceptInviteInput) (*struct{}, error) {
		if err := svc.AcceptInvite(ctx, in.Body.Token, in.Body.Password, in.Body.AcceptedLegal); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type ForgotPasswordInput struct {
		Body struct {
			Email string `json:"email" format:"email" required:"true"`
		}
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID:   "authForgotPassword",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/auth/forgot-password",
		Summary:       "Request a password reset email",
		Tags:          []string{"Auth"},
		DefaultStatus: http.StatusAccepted,
	}, func(ctx context.Context, in *ForgotPasswordInput) (*struct{}, error) {
		svc.RequestPasswordReset(ctx, in.Body.Email)
		return nil, nil
	})

	type ResetPasswordInput struct {
		Body struct {
			Token       string `json:"token" minLength:"16" required:"true"`
			NewPassword string `json:"newPassword" minLength:"8" maxLength:"128" required:"true"`
		}
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID:   "authResetPassword",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/auth/reset-password",
		Summary:       "Complete a password reset using an emailed token",
		Tags:          []string{"Auth"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *ResetPasswordInput) (*struct{}, error) {
		if err := svc.ResetPassword(ctx, in.Body.Token, in.Body.NewPassword); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})
}
