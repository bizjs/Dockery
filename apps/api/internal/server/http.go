package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"api/internal/conf"
	"api/internal/httpapi"
	"api/internal/service"

	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"github.com/rs/cors"
)

type HTTPServer struct {
	server  *http.Server
	network string
	logger  *slog.Logger
}

func NewHTTPServer(config *conf.Server, svcs *service.Services, logger *slog.Logger) *HTTPServer {
	notFound := func(*echo.Context) error { return echo.ErrNotFound }
	e := echo.NewWithConfig(echo.Config{
		Logger:                       logger,
		HTTPErrorHandler:             httpapi.HandleError,
		Validator:                    httpapi.NewValidator(),
		IPExtractor:                  clientIP,
		NoGroupAutoRegister404Routes: true,
		Router: echo.NewRouter(echo.RouterConfig{
			// This option selects URL.Path, which Go has already decoded.
			// Repository scopes must use the same names as Distribution.
			UseEscapedPathForMatching: true,
			MethodNotAllowedHandler:   notFound,
			OptionsMethodHandler:      notFound,
		}),
	})
	e.Pre(redirectCanonicalPath)
	e.Use(middleware.SecureWithConfig(middleware.SecureConfig{
		XSSProtection:      "0",
		ContentTypeNosniff: "nosniff",
		XFrameOptions:      "DENY",
		ReferrerPolicy:     "strict-origin-when-cross-origin",
	}), middleware.Recover(), requestID, requireSameOrigin)
	if timeout := config.HTTP.Timeout; timeout == nil {
		e.Use(requestTimeout(time.Second))
	} else if *timeout > 0 {
		e.Use(requestTimeout(*timeout))
	}
	registerRoutes(e, svcs)

	crossOrigin := cors.New(cors.Options{
		AllowedOrigins: []string{"*"},
		AllowedMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"},
		AllowedHeaders: []string{"Origin", "Content-Type", "Accept", "Authorization"},
		MaxAge:         86400,
	})
	network, address := config.HTTP.Network, config.HTTP.Addr
	if network == "" {
		network = "tcp"
	}
	if address == "" {
		address = ":0"
	}
	return &HTTPServer{
		server:  &http.Server{Addr: address, Handler: crossOrigin.Handler(e), ErrorLog: slog.NewLogLogger(logger.Handler(), slog.LevelError)},
		network: network,
		logger:  logger,
	}
}

func (s *HTTPServer) Run(ctx context.Context) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, s.network, s.server.Addr)
	if err != nil {
		return err
	}
	s.logger.Info("HTTP server listening", "address", listener.Addr().String())
	done := make(chan error, 1)
	go func() { done <- s.server.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		s.logger.Info("HTTP server stopping")
		shutdownErr := s.server.Shutdown(context.Background())
		serveErr := <-done
		if errors.Is(serveErr, http.ErrServerClosed) {
			serveErr = nil
		}
		return errors.Join(shutdownErr, serveErr)
	}
}

var validRequestID = regexp.MustCompile(`^[a-zA-Z0-9-]{1,128}$`)

func requestID(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		id := c.Request().Header.Get(echo.HeaderXRequestID)
		if !validRequestID.MatchString(id) {
			id = uuid.NewString()
		}
		c.Response().Header().Set(echo.HeaderXRequestID, id)
		return next(c)
	}
}

func clientIP(r *http.Request) string {
	if realIP := strings.TrimSpace(r.Header.Get(echo.HeaderXRealIP)); realIP != "" {
		return realIP
	}
	if forwarded := r.Header.Get(echo.HeaderXForwardedFor); forwarded != "" {
		first, _, _ := strings.Cut(forwarded, ",")
		return strings.TrimSpace(first)
	}
	return echo.ExtractIPDirect()(r)
}

func requestTimeout(timeout time.Duration) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			r := c.Request()
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			c.SetRequest(r.WithContext(ctx))
			return next(c)
		}
	}
}

func redirectCanonicalPath(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		request := c.Request()
		requestURL := request.URL
		cleaned := path.Clean("/" + strings.TrimPrefix(requestURL.Path, "/"))
		if cleaned == requestURL.Path {
			return next(c)
		}
		// Never redirect non-safe methods on /v2/*; reject dot-segments and
		// duplicate slashes directly so write paths stay canonical.
		if request.Method != http.MethodGet && request.Method != http.MethodHead &&
			(strings.HasPrefix(requestURL.Path, "/v2/") || strings.HasPrefix(cleaned, "/v2/")) {
			return echo.ErrNotFound
		}
		target := *requestURL
		target.Path = cleaned
		// RequestURI keeps this escaped spelling when it decodes to Path.
		target.RawPath = path.Clean(requestURL.EscapedPath())
		return c.Redirect(http.StatusMovedPermanently, target.RequestURI())
	}
}

// requireSameOrigin rejects cross-site and same-site-different-origin browser
// mutations on /api/* (excluding internal webhooks) using Sec-Fetch-Site and
// Origin headers. Non-browser clients that omit both headers are unaffected.
func requireSameOrigin(next echo.HandlerFunc) echo.HandlerFunc {
	forbidden := httpapi.ErrForbidden.WithMessage("cross-origin request blocked")
	return func(c *echo.Context) error {
		r := c.Request()
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			return next(c)
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/api/internal/") {
			return next(c)
		}
		if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" && sfs != "same-origin" && sfs != "none" {
			return forbidden
		}
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || !strings.EqualFold(u.Host, r.Host) {
				return forbidden
			}
		}
		return next(c)
	}
}
