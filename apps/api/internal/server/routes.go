package server

import (
	"net/http"
	"regexp"

	"api/internal/service"

	"github.com/labstack/echo/v5"
)

func registerRoutes(e *echo.Echo, svcs *service.Services) {
	e.GET("/healthz", svcs.System.Liveness)
	e.GET("/readyz", svcs.System.Readiness)
	e.GET("/ping", svcs.System.Ping)
	e.GET("/token", svcs.Token.Issue)
	e.POST("/api/internal/registry-events", svcs.Webhook.Handle)

	e.POST("/api/auth/login", svcs.Auth.Login)
	authenticated := e.Group("/api", svcs.Auth.RequireSession)
	authenticated.POST("/auth/logout", svcs.Auth.Logout)
	authenticated.GET("/auth/me", svcs.Auth.Me)
	authenticated.PUT("/users/:id/password", svcs.User.SetPassword)

	admin := authenticated.Group("", service.RequireAdmin)
	admin.GET("/users", svcs.User.List)
	admin.POST("/users", svcs.User.Create)
	admin.GET("/users/:id", svcs.User.Get)
	admin.PATCH("/users/:id", svcs.User.Update)
	admin.DELETE("/users/:id", svcs.User.Delete)
	admin.GET("/users/:id/permissions", svcs.Permission.ListForUser)
	admin.POST("/users/:id/permissions", svcs.Permission.GrantBatch)
	admin.PATCH("/permissions/:id", svcs.Permission.Update)
	admin.DELETE("/permissions/:id", svcs.Permission.Revoke)
	admin.POST("/admin/gc", svcs.Admin.TriggerGC)
	admin.POST("/admin/rotate-signing-key", svcs.Admin.RotateKey)
	admin.GET("/admin/registry-policy", svcs.RegistryPolicy.Get)
	admin.PATCH("/admin/registry-policy", svcs.RegistryPolicy.Update)
	admin.GET("/audit", svcs.Admin.Audit)

	authenticated.GET("/registry/catalog", svcs.Registry.Catalog)
	authenticated.GET("/registry/overview", svcs.Registry.Overview)
	registerRegistryRoutes(e, svcs)
}

// Repository names can contain slashes. Echo captures the remaining path
// with a terminal wildcard, then only these exact method and suffix pairs
// are dispatched. Authorization runs after a route has been recognized.
func registerRegistryRoutes(e *echo.Echo, svcs *service.Services) {
	session := svcs.Auth.RequireSession
	e.Any("/api/registry/*", matchRepositoryRoutes(
		newRepositoryRoute(http.MethodGet, `^(?P<name>.+)/tags$`, session(svcs.Registry.Tags)),
		newRepositoryRoute(http.MethodGet, `^(?P<name>.+)/tags/details$`, session(svcs.Registry.TagDetails)),
		newRepositoryRoute(http.MethodGet, `^(?P<name>.+)/manifests/(?P<ref>[^/]+)$`, session(svcs.Registry.GetManifest)),
		newRepositoryRoute(http.MethodDelete, `^(?P<name>.+)/manifests/(?P<ref>[^/]+)$`, session(svcs.Registry.DeleteManifest)),
		newRepositoryRoute(http.MethodGet, `^(?P<name>.+)/blobs/(?P<digest>[^/]+)$`, session(svcs.Registry.GetBlob)),
	))
	e.Any("/v2/*", matchRepositoryRoutes(
		newRepositoryRoute(http.MethodPut, `^(?P<name>.+)/manifests/(?P<reference>[^/]+)$`, svcs.TagGuard.PutManifest),
	))
}

type repositoryRoute struct {
	method  string
	path    *regexp.Regexp
	handler echo.HandlerFunc
}

func newRepositoryRoute(method, path string, handler echo.HandlerFunc) repositoryRoute {
	return repositoryRoute{method: method, path: regexp.MustCompile(path), handler: handler}
}

func matchRepositoryRoutes(routes ...repositoryRoute) echo.HandlerFunc {
	return func(c *echo.Context) error {
		for _, route := range routes {
			if c.Request().Method != route.method {
				continue
			}
			match := route.path.FindStringSubmatch(c.Param("*"))
			if match == nil {
				continue
			}
			params := c.PathValues()[:0]
			for i, name := range route.path.SubexpNames()[1:] {
				params = append(params, echo.PathValue{Name: name, Value: match[i+1]})
			}
			c.SetPathValues(params)
			return route.handler(c)
		}
		return echo.ErrNotFound
	}
}
