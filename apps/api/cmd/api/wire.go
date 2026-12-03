//go:build wireinject
// +build wireinject

// The build tag makes sure the stub is not built in the final build.

package main

import (
	"log/slog"

	"api/internal/biz"
	"api/internal/conf"
	"api/internal/data"
	"api/internal/server"
	"api/internal/service"

	"github.com/google/wire"
)

// wireApp assembles the Dockery application.
func wireApp(*conf.Server, *conf.Data, *conf.Dockery, *slog.Logger) (*application, func(), error) {
	panic(wire.Build(
		server.ProviderSet,
		data.ProviderSet,
		biz.ProviderSet,
		service.ProviderSet,
		newApp,
	))
}
