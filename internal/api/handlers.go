package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/bugrahana/go-cloud-scheduler/internal/cost"
	"github.com/bugrahana/go-cloud-scheduler/internal/data"
	"github.com/bugrahana/go-cloud-scheduler/internal/provider"
	"github.com/bugrahana/go-cloud-scheduler/internal/rbac"
	"github.com/gin-gonic/gin"
)

// ---- auth ----

func (a *App) login(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	u, err := rbac.Login(a.svc.Store(), req.Username, req.Password)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"token": u.Token, "role": u.Role, "username": u.Username})
}

// ---- instances ----

func (a *App) listInstances(c *gin.Context) {
	list, err := a.svc.Provider().ListInstances(c.Request.Context())
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, list)
}

func (a *App) getInstance(c *gin.Context) {
	in, err := a.svc.Provider().GetInstance(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, in)
}

func (a *App) createInstance(c *gin.Context) {
	var spec provider.CreateSpec
	if err := c.ShouldBindJSON(&spec); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	in, err := a.svc.Provider().CreateInstance(c.Request.Context(), spec)
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, in)
}

func (a *App) deleteInstance(c *gin.Context) {
	if err := a.svc.Provider().DeleteInstance(c.Request.Context(), c.Param("id")); err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

// instanceOp handles PUT /v1/instances/:id/:op where op is start|stop|reboot.
// start/stop go through the service so a Job is recorded; reboot is direct.
func (a *App) instanceOp(c *gin.Context) {
	id := c.Param("id")
	op := c.Param("op")
	ctx := c.Request.Context()
	switch op {
	case data.ActionStart, data.ActionStop:
		job, err := a.svc.RunAction(ctx, op, data.TargetInstance, id, nil, c.GetString("username"))
		if err != nil {
			writeProviderErr(c, err)
			return
		}
		c.JSON(http.StatusOK, job)
	case "reboot":
		if err := a.svc.Provider().RebootInstance(ctx, id); err != nil {
			writeProviderErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "rebooting"})
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown op " + op})
	}
}

// ---- groups ----

func (a *App) listGroups(c *gin.Context) {
	gs, err := a.svc.Store().ListGroups()
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gs)
}

func (a *App) createGroup(c *gin.Context) {
	var g data.Group
	if err := c.ShouldBindJSON(&g); err != nil || g.Name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name required"})
		return
	}
	if err := a.svc.Store().CreateGroup(&g); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, g)
}

func (a *App) getGroup(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	g, err := a.svc.Store().GetGroup(id)
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, g)
}

func (a *App) deleteGroup(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if err := a.svc.Store().DeleteGroup(id); err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

func (a *App) groupMembers(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	ids, err := a.svc.Store().GroupMemberIDs(id)
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"instance_ids": ids})
}

func (a *App) setGroupMembers(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		InstanceIDs []string `json:"instance_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	if err := a.svc.Store().SetGroupMembers(id, req.InstanceIDs); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "count": len(req.InstanceIDs)})
}

// groupOp handles POST /v1/groups/:id/:op where op is start|stop.
func (a *App) groupOp(c *gin.Context) {
	op := c.Param("op")
	if op != data.ActionStart && op != data.ActionStop {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown op " + op})
		return
	}
	job, err := a.svc.RunAction(c.Request.Context(), op, data.TargetGroup, c.Param("id"), nil, c.GetString("username"))
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, job)
}

// ---- schedules ----

func (a *App) listSchedules(c *gin.Context) {
	scs, err := a.svc.Store().ListSchedules()
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, scs)
}

func (a *App) createSchedule(c *gin.Context) {
	var sc data.Schedule
	if err := c.ShouldBindJSON(&sc); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	if err := a.svc.CreateSchedule(c.Request.Context(), &sc); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, sc)
}

func (a *App) toggleSchedule(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	sc, err := a.svc.SetScheduleEnabled(id, req.Enabled)
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, sc)
}

func (a *App) runScheduleNow(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	job, err := a.svc.RunScheduleNow(c.Request.Context(), id, c.GetString("username"))
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, job)
}

func (a *App) deleteSchedule(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if err := a.svc.Store().DeleteSchedule(id); err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

// ---- jobs ----

func (a *App) listJobs(c *gin.Context) {
	limit := 50
	if v := c.Query("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	js, err := a.svc.Store().ListJobs(limit)
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, js)
}

func (a *App) getJob(c *gin.Context) {
	j, err := a.svc.Store().GetJob(c.Param("id"))
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, j)
}

// retryJob re-runs a failed job's action as a new job.
func (a *App) retryJob(c *gin.Context) {
	job, err := a.svc.RetryJob(c.Request.Context(), c.Param("id"), c.GetString("username"))
	if err != nil {
		if errors.Is(err, data.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, job)
}

// ---- cost ----

func (a *App) costExportCSV(c *gin.Context) {
	lines, err := cost.Lines(c.Request.Context(), a.svc.Provider())
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.Header("Content-Type", "text/csv")
	c.Header("Content-Disposition", `attachment; filename="cost-report.csv"`)
	if err := cost.WriteCSV(c.Writer, lines); err != nil {
		_ = c.Error(err)
	}
}

// ---- users (admin, except change-password which is self-service) ----

func (a *App) listUsers(c *gin.Context) {
	us, err := a.svc.Store().ListUsers()
	if err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, us)
}

func (a *App) createUser(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Username == "" || req.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "username, password and role required"})
		return
	}
	u, err := rbac.CreateUser(a.svc.Store(), req.Username, req.Password, req.Role)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"id": u.ID, "username": u.Username, "role": u.Role, "token": u.Token})
}

func (a *App) deleteUser(c *gin.Context) {
	id := c.Param("id")
	// an admin cannot delete their own account (avoids locking everyone out)
	if u, err := a.svc.Store().ListUsers(); err == nil {
		for _, x := range u {
			if x.ID == id && x.Username == c.GetString("username") {
				c.JSON(http.StatusBadRequest, gin.H{"error": "cannot delete your own account"})
				return
			}
		}
	}
	if err := a.svc.Store().DeleteUser(id); err != nil {
		writeProviderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

// changePassword lets any authenticated user rotate their own password (and
// token). It re-verifies the old password rather than trusting the session.
func (a *App) changePassword(c *gin.Context) {
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.NewPassword == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "old_password and new_password required"})
		return
	}
	u, err := rbac.ChangePassword(a.svc.Store(), c.GetString("username"), req.OldPassword, req.NewPassword)
	if err != nil {
		if errors.Is(err, rbac.ErrInvalidCredentials) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "old password is wrong"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "token": u.Token})
}
