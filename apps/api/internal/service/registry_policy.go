package service

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"api/internal/biz"
	"api/internal/httpapi"

	"github.com/labstack/echo/v5"
)

type RegistryPolicyService struct {
	policy *biz.RegistryPolicyBiz
	audit  *biz.AuditUsecase
}

func NewRegistryPolicyService(policy *biz.RegistryPolicyBiz, audit *biz.AuditUsecase) *RegistryPolicyService {
	return &RegistryPolicyService{policy: policy, audit: audit}
}

type RegistryPolicyView struct {
	PreventTagOverwrite bool     `json:"prevent_tag_overwrite"`
	OverwriteExclusions []string `json:"overwrite_exclusions"`
	Version             int64    `json:"version"`
	UpdatedAt           int64    `json:"updated_at"`
	UpdatedBy           string   `json:"updated_by"`
}

type UpdateRegistryPolicyRequest struct {
	PreventTagOverwrite *bool     `json:"prevent_tag_overwrite" validate:"required"`
	OverwriteExclusions *[]string `json:"overwrite_exclusions" validate:"omitempty,max=128,dive,max=128"`
	Version             *int64    `json:"version" validate:"required,min=0"`
}

func (s *RegistryPolicyService) Get(ctx *echo.Context) error {
	p, err := s.policy.Get()
	if err != nil {
		return httpapi.ErrInternal.WithCause(err)
	}
	return httpapi.Success(ctx, toRegistryPolicyView(p))
}

func (s *RegistryPolicyService) Update(ctx *echo.Context) error {
	var req UpdateRegistryPolicyRequest
	if err := httpapi.BindBody(ctx, &req); err != nil {
		return err
	}

	before, err := s.policy.Get()
	if err != nil {
		return httpapi.ErrInternal.WithCause(err)
	}
	actor := sessionUsername(ctx)
	overwriteExclusions := before.OverwriteExclusions
	if req.OverwriteExclusions != nil {
		overwriteExclusions = *req.OverwriteExclusions
	}
	updated, err := s.policy.Update(
		ctx.Request().Context(),
		*req.Version,
		*req.PreventTagOverwrite,
		overwriteExclusions,
		actor,
	)
	if err != nil {
		switch {
		case errors.Is(err, biz.ErrRegistryPolicyConflict):
			return httpapi.NewError(http.StatusConflict, 40902, "registry policy was changed by another administrator")
		case errors.Is(err, biz.ErrRegistryPolicyInvalid):
			return httpapi.NewError(http.StatusUnprocessableEntity, 42202, err.Error())
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			return httpapi.NewError(http.StatusServiceUnavailable, 50301, "registry policy switch timed out")
		default:
			return httpapi.ErrInternal.WithCause(err)
		}
	}

	if before.PreventTagOverwrite != updated.PreventTagOverwrite ||
		!slices.Equal(before.OverwriteExclusions, updated.OverwriteExclusions) {
		s.audit.Write(ctx.Request().Context(), biz.AuditEntry{
			Actor:    actor,
			Action:   biz.ActionRegistryPolicyUpdated,
			Target:   "tag-overwrite-protection",
			ClientIP: ctx.RealIP(),
			Success:  true,
			Detail: map[string]any{
				"before": map[string]any{
					"prevent_tag_overwrite": before.PreventTagOverwrite,
					"overwrite_exclusions":  before.OverwriteExclusions,
				},
				"after": map[string]any{
					"prevent_tag_overwrite": updated.PreventTagOverwrite,
					"overwrite_exclusions":  updated.OverwriteExclusions,
				},
				"version": updated.Version,
			},
		})
	}
	return httpapi.Success(ctx, toRegistryPolicyView(updated))
}

func toRegistryPolicyView(p *biz.RegistryPolicy) RegistryPolicyView {
	updatedAt := int64(0)
	if !p.UpdatedAt.Equal(time.Time{}) {
		updatedAt = p.UpdatedAt.Unix()
	}
	return RegistryPolicyView{
		PreventTagOverwrite: p.PreventTagOverwrite,
		OverwriteExclusions: p.OverwriteExclusions,
		Version:             p.Version,
		UpdatedAt:           updatedAt,
		UpdatedBy:           p.UpdatedBy,
	}
}
