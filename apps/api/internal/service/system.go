package service

import (
	"api/internal/httpapi"

	"github.com/labstack/echo/v5"
)

type healthStatus struct {
	Status string `json:"status"`
}

// Health reports that the HTTP server is running after bootstrap.
func Health(ctx *echo.Context) error {
	return httpapi.Success(ctx, healthStatus{Status: "ok"})
}

type pingReq struct {
	Name string `json:"name" validate:"required,min=1,max=32"`
}

type pingResp struct {
	Pong string `json:"pong"`
}

// Ping returns the validated name in the standard API envelope.
func Ping(ctx *echo.Context) error {
	var req pingReq
	if err := httpapi.BindQuery(ctx, &req); err != nil {
		return err
	}
	return httpapi.Success(ctx, pingResp{Pong: req.Name})
}
