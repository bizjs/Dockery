package service

import (
	"api/internal/httpapi"

	"github.com/labstack/echo/v5"
)

// SystemService serves the liveness, readiness and ping endpoints.
type SystemService struct{}

func NewSystemService() *SystemService { return &SystemService{} }

type healthStatus struct {
	Status string `json:"status"`
}

// Liveness returns 200 as long as the process is running.
func (s *SystemService) Liveness(ctx *echo.Context) error {
	return httpapi.Success(ctx, healthStatus{Status: "ok"})
}

// Readiness returns 200 once all downstream dependencies are ready.
// M2 will extend this to check the ent client and the JWT signing key
// files; for now liveness implies readiness.
func (s *SystemService) Readiness(ctx *echo.Context) error {
	return httpapi.Success(ctx, healthStatus{Status: "ok"})
}

type pingReq struct {
	Name string `form:"name" json:"name" validate:"required,min=1,max=32"`
}

type pingResp struct {
	Pong string `json:"pong"`
}

// Ping returns the validated name in the standard API envelope.
func (s *SystemService) Ping(ctx *echo.Context) error {
	var req pingReq
	if err := httpapi.BindQuery(ctx, &req); err != nil {
		return err
	}
	return httpapi.Success(ctx, pingResp{Pong: req.Name})
}
