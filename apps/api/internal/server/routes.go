package server

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"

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
	const registryPrefix = "/api/registry/"
	session := svcs.Auth.RequireSession
	// An unescaped /manifests/tags selects a manifest. Encoding the full
	// repository name lets a repository ending in /manifests retain its tag list.
	e.Any(registryPrefix+"*", matchRepositoryRoutes(registryPrefix,
		newRepositoryRoute(http.MethodGet, `^(?P<name>.+)/manifests/(?P<ref>[^/]+)$`, session(svcs.Registry.GetManifest)),
		newRepositoryRoute(http.MethodGet, `^(?P<name>.+)/tags$`, session(svcs.Registry.Tags)),
		newRepositoryRoute(http.MethodGet, `^(?P<name>.+)/tags/details$`, session(svcs.Registry.TagDetails)),
		newRepositoryRoute(http.MethodDelete, `^(?P<name>.+)/manifests/(?P<ref>[^/]+)$`, session(svcs.Registry.DeleteManifest)),
		newRepositoryRoute(http.MethodGet, `^(?P<name>.+)/blobs/(?P<digest>[^/]+)$`, session(svcs.Registry.GetBlob)),
	))
	e.Any("/v2/*", matchRepositoryRoutes("",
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

func matchRepositoryRoutes(escapedPrefix string, routes ...repositoryRoute) echo.HandlerFunc {
	return func(c *echo.Context) error {
		request := c.Request()
		var route *repositoryRoute
		var match []string
		if escapedPrefix != "" {
			if escaped, ok := strings.CutPrefix(request.URL.EscapedPath(), escapedPrefix); ok {
				route, match = findRepositoryRoute(routes, request.Method, escaped)
			}
		}
		unescape := route != nil
		if route == nil {
			route, match = findRepositoryRoute(routes, request.Method, c.Param("*"))
			if route == nil {
				return echo.ErrNotFound
			}
		}

		params := c.PathValues()[:0]
		for i, name := range route.path.SubexpNames()[1:] {
			value := match[i+1]
			if unescape {
				var err error
				value, err = url.PathUnescape(value)
				if err != nil || (name != "name" && strings.Contains(value, "/")) {
					return echo.ErrNotFound
				}
			}
			params = append(params, echo.PathValue{Name: name, Value: value})
		}
		c.SetPathValues(params)
		return route.handler(c)
	}
}

func findRepositoryRoute(routes []repositoryRoute, method, path string) (*repositoryRoute, []string) {
	for i := range routes {
		route := &routes[i]
		if route.method == method {
			if match := route.path.FindStringSubmatch(path); match != nil {
				return route, match
			}
		}
	}
	return nil, nil
}
