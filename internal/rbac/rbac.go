// Package rbac provides Casbin-based authorization and local-account auth
// with bearer-token login.
package rbac

import (
	"github.com/casbin/casbin/v2"
	"github.com/casbin/casbin/v2/model"
)

// Roles. operator inherits viewer; admin inherits operator.
const modelConf = `
[request_definition]
r = sub, obj, act
[policy_definition]
p = sub, obj, act
[role_definition]
g = _, _
[policy_effect]
e = some(where (p.eft == allow))
[matchers]
m = g(r.sub, p.sub) && keyMatch(r.obj, p.obj) && (r.act == p.act || p.act == "*")
`

// RBAC wraps a Casbin enforcer loaded with the default policy.
type RBAC struct {
	enf *casbin.Enforcer
}

// New builds an enforcer with the in-code policy.
func New() (*RBAC, error) {
	m, err := model.NewModelFromString(modelConf)
	if err != nil {
		return nil, err
	}
	e, err := casbin.NewEnforcer(m)
	if err != nil {
		return nil, err
	}

	// viewer gets explicit read-only resources (not /v1/* — that would also
	// expose admin-only surfaces like /v1/users). Every role may change its
	// own password.
	policies := [][]string{
		{"viewer", "/v1/instances*", "GET"},
		{"viewer", "/v1/groups*", "GET"},
		{"viewer", "/v1/schedules*", "GET"},
		{"viewer", "/v1/jobs*", "GET"},
		{"viewer", "/v1/cost*", "GET"},
		{"viewer", "/v1/images", "GET"},
		{"viewer", "/v1/instance-types", "GET"},
		{"viewer", "/v1/me", "GET"},
		{"viewer", "/v1/users/change-password", "POST"},
		{"operator", "/v1/instances*", "*"},
		{"operator", "/v1/groups*", "*"},
		{"operator", "/v1/schedules*", "*"},
		{"operator", "/v1/jobs*", "*"},
		{"admin", "/v1/*", "*"},
	}
	for _, p := range policies {
		if _, err := e.AddPolicy(p[0], p[1], p[2]); err != nil {
			return nil, err
		}
	}
	if _, err := e.AddGroupingPolicy("operator", "viewer"); err != nil {
		return nil, err
	}
	if _, err := e.AddGroupingPolicy("admin", "operator"); err != nil {
		return nil, err
	}
	return &RBAC{enf: e}, nil
}

// Allowed reports whether a role may call method on path.
func (rb *RBAC) Allowed(role, path, method string) (bool, error) {
	return rb.enf.Enforce(role, path, method)
}
