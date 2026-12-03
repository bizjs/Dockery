package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"api/internal/biz"
	"api/internal/conf"
	"api/internal/server"

	_ "go.uber.org/automaxprocs"
)

// Set at build time with -ldflags "-X main.Version=x.y.z".
var Version string

type application struct {
	server     *server.HTTPServer
	users      *biz.UserUsecase
	policy     *biz.RegistryPolicyBiz
	meta       *biz.RepoMetaUsecase
	reconciler *biz.Reconciler
	config     *conf.Dockery
}

func newApp(
	httpServer *server.HTTPServer,
	users *biz.UserUsecase,
	policy *biz.RegistryPolicyBiz,
	meta *biz.RepoMetaUsecase,
	reconciler *biz.Reconciler,
	config *conf.Dockery,
) *application {
	return &application{httpServer, users, policy, meta, reconciler, config}
}

func (a *application) run(ctx context.Context) error {
	defer a.meta.Close()
	if err := a.bootstrap(ctx); err != nil {
		return err
	}
	a.reconciler.Start()
	defer a.reconciler.Stop()
	return a.server.Run(ctx)
}

func (a *application) bootstrap(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := a.policy.Initialize(ctx); err != nil {
		return fmt.Errorf("initialize registry policy: %w", err)
	}
	username, password := a.config.Admin.Username, a.config.Admin.Password
	if value := os.Getenv("DOCKERY_ADMIN_USERNAME"); value != "" {
		username = value
	}
	if value := os.Getenv("DOCKERY_ADMIN_PASSWORD"); value != "" {
		password = value
	}
	if err := a.users.EnsureAdmin(ctx, username, password); err != nil {
		if errors.Is(err, biz.ErrAdminPasswordUnset) {
			return fmt.Errorf("users table is empty and DOCKERY_ADMIN_PASSWORD is not set; set the env (or dockery.admin.password in config) and retry")
		}
		return fmt.Errorf("ensure admin: %w", err)
	}
	return nil
}

func main() {
	configPath := flag.String("conf", "../../configs", "config file or directory")
	flag.Parse()
	host, _ := os.Hostname()
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil)).With(
		"service.id", host, "service.name", "dockery-api", "service.version", Version,
	)
	config, err := conf.Load(*configPath)
	if err != nil {
		logger.Error("load configuration", "error", err)
		os.Exit(1)
	}
	args := flag.Args()
	if len(args) != 0 && args[0] == "user" {
		os.Exit(runUserCommand(args[1:], &config.Data, logger))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, config, logger); err != nil {
		logger.Error("Dockery API stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, config *conf.Bootstrap, logger *slog.Logger) error {
	app, cleanup, err := wireApp(&config.Server, &config.Data, config.Dockery, logger)
	if err != nil {
		return err
	}
	defer cleanup()
	return app.run(ctx)
}
