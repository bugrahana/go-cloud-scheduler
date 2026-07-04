// Package api wires the HTTP layer (Gin): auth/RBAC middleware and the
// instance, group, schedule, job, user and cost endpoints.
package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/bugrahana/go-cloud-scheduler/internal/cost"
	"github.com/bugrahana/go-cloud-scheduler/internal/data"
	"github.com/bugrahana/go-cloud-scheduler/internal/provider"
	"github.com/bugrahana/go-cloud-scheduler/internal/rbac"
	"github.com/bugrahana/go-cloud-scheduler/internal/service"
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// App holds the dependencies the handlers need.
type App struct {
	svc    *service.Service
	rbac   *rbac.RBAC
	webDir string
}

// New builds an App.
func New(svc *service.Service, rb *rbac.RBAC, webDir string) *App {
	return &App{svc: svc, rbac: rb, webDir: webDir}
}

// Router builds the Gin engine with all routes and middleware.
func (a *App) Router() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	r.Use(cors.New(cors.Config{
		AllowOrigins:  []string{"*"},
		AllowMethods:  []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:  []string{"Origin", "Content-Type", "Accept", "Authorization"},
		ExposeHeaders: []string{"Content-Length"},
	}))

	r.GET("/health", a.health)
	r.POST("/login", a.login)

	reg := prometheus.NewRegistry()
	reg.MustRegister(newMetricsCollector(a.svc))
	r.GET("/metrics", gin.WrapH(promhttp.HandlerFor(reg, promhttp.HandlerOpts{})))
	registerDocs(r)
	if a.webDir != "" {
		r.StaticFile("/", a.webDir+"/index.html")
		r.Static("/static", a.webDir)
	}

	v1 := r.Group("/v1")
	v1.Use(a.authMiddleware, a.authzMiddleware)
	{
		v1.GET("/me", a.me)

		v1.GET("/images", a.listImages)
		v1.GET("/instance-types", a.listInstanceTypes)

		v1.GET("/instances", a.listInstances)
		v1.POST("/instances", a.createInstance)
		v1.GET("/instances/:id", a.getInstance)
		v1.DELETE("/instances/:id", a.deleteInstance)
		v1.PUT("/instances/:id/:op", a.instanceOp)

		v1.GET("/groups", a.listGroups)
		v1.POST("/groups", a.createGroup)
		v1.GET("/groups/:id", a.getGroup)
		v1.DELETE("/groups/:id", a.deleteGroup)
		v1.GET("/groups/:id/members", a.groupMembers)
		v1.POST("/groups/:id/members", a.setGroupMembers)
		v1.POST("/groups/:id/:op", a.groupOp)

		v1.GET("/schedules", a.listSchedules)
		v1.POST("/schedules", a.createSchedule)
		v1.PATCH("/schedules/:id", a.toggleSchedule)
		v1.POST("/schedules/:id/run", a.runScheduleNow)
		v1.DELETE("/schedules/:id", a.deleteSchedule)

		v1.GET("/jobs", a.listJobs)
		v1.GET("/jobs/:id", a.getJob)
		v1.POST("/jobs/:id/retry", a.retryJob)

		v1.GET("/cost/total", a.costTotal)
		v1.GET("/cost/export.csv", a.costExportCSV)

		v1.GET("/users", a.listUsers)
		v1.POST("/users", a.createUser)
		v1.DELETE("/users/:id", a.deleteUser)
		v1.POST("/users/change-password", a.changePassword)
	}
	return r
}

// ---- middleware ----

func (a *App) authMiddleware(c *gin.Context) {
	token := strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer ")
	token = strings.TrimSpace(token)
	if token == "" {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing bearer token"})
		return
	}
	u, err := a.svc.Store().GetUserByToken(token)
	if err != nil {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
		return
	}
	c.Set("role", u.Role)
	c.Set("username", u.Username)
	c.Next()
}

func (a *App) authzMiddleware(c *gin.Context) {
	role, _ := c.Get("role")
	ok, err := a.rbac.Allowed(role.(string), c.Request.URL.Path, c.Request.Method)
	if err != nil {
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "authz error"})
		return
	}
	if !ok {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "forbidden for role " + role.(string)})
		return
	}
	c.Next()
}

// ---- helpers ----

func writeProviderErr(c *gin.Context, err error) {
	switch {
	case errors.Is(err, provider.ErrNotFound), errors.Is(err, data.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
	case errors.Is(err, provider.ErrInvalidSpec):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, provider.ErrInvalidState):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

func parseUintParam(c *gin.Context, name string) (uint, bool) {
	v, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid " + name})
		return 0, false
	}
	return uint(v), true
}

// ---- generic ----

func (a *App) health(c *gin.Context) {
	if err := a.svc.Store().Ping(); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "DOWN", "db": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "UP", "db": "ok"})
}

func (a *App) me(c *gin.Context) {
	role, _ := c.Get("role")
	user, _ := c.Get("username")
	c.JSON(http.StatusOK, gin.H{"username": user, "role": role})
}

func (a *App) listImages(c *gin.Context) {
	imgs, err := a.svc.Provider().ListImages(c.Request.Context())
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, imgs)
}

func (a *App) listInstanceTypes(c *gin.Context) {
	types, err := a.svc.Provider().ListInstanceTypes(c.Request.Context())
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, types)
}

func (a *App) costTotal(c *gin.Context) {
	sum, err := cost.Summarize(c.Request.Context(), a.svc.Provider())
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, sum)
}
