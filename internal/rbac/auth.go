package rbac

import (
	"errors"

	"github.com/bugrahana/go-cloud-scheduler/internal/data"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// ErrInvalidCredentials is returned when login fails.
var ErrInvalidCredentials = errors.New("invalid credentials")

// HashPassword returns a bcrypt hash.
func HashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return string(b), err
}

// CheckPassword verifies a password against a bcrypt hash.
func CheckPassword(hash, pw string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

// SeededUser is a default account returned by SeedDefaultUsers for logging.
type SeededUser struct {
	Username string
	Password string
	Role     string
	Token    string
}

// SeedDefaultUsers creates admin/operator/viewer accounts if no users exist.
// Passwords come from the provided map (env-driven); it returns the created
// accounts so the caller can log the tokens once on first boot.
func SeedDefaultUsers(store *data.Store, passwords map[string]string) ([]SeededUser, error) {
	if _, err := store.GetUserByUsername("admin"); err == nil {
		return nil, nil // already seeded
	} else if !errors.Is(err, data.ErrNotFound) {
		return nil, err
	}

	defs := []struct{ user, role string }{
		{"admin", data.RoleAdmin},
		{"operator", data.RoleOperator},
		{"viewer", data.RoleViewer},
	}
	var out []SeededUser
	for _, d := range defs {
		pw := passwords[d.user]
		if pw == "" {
			pw = d.user + "123" // dev default
		}
		hash, err := HashPassword(pw)
		if err != nil {
			return nil, err
		}
		token := uuid.NewString()
		u := &data.User{
			ID:           uuid.NewString(),
			Username:     d.user,
			PasswordHash: hash,
			Role:         d.role,
			Token:        token,
		}
		if err := store.CreateUser(u); err != nil {
			return nil, err
		}
		out = append(out, SeededUser{Username: d.user, Password: pw, Role: d.role, Token: token})
	}
	return out, nil
}

// ErrBadRole is returned when creating a user with an unknown role.
var ErrBadRole = errors.New("role must be admin, operator or viewer")

// CreateUser creates a local account with a fresh token.
func CreateUser(store *data.Store, username, password, role string) (*data.User, error) {
	switch role {
	case data.RoleAdmin, data.RoleOperator, data.RoleViewer:
	default:
		return nil, ErrBadRole
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	u := &data.User{
		ID:           uuid.NewString(),
		Username:     username,
		PasswordHash: hash,
		Role:         role,
		Token:        uuid.NewString(),
	}
	if err := store.CreateUser(u); err != nil {
		return nil, err
	}
	return u, nil
}

// ChangePassword verifies the old password, stores a new hash and rotates the
// bearer token (so stolen tokens die with the old password).
func ChangePassword(store *data.Store, username, oldPw, newPw string) (*data.User, error) {
	u, err := Login(store, username, oldPw)
	if err != nil {
		return nil, err
	}
	hash, err := HashPassword(newPw)
	if err != nil {
		return nil, err
	}
	u.PasswordHash = hash
	u.Token = uuid.NewString()
	if err := store.SaveUser(u); err != nil {
		return nil, err
	}
	return u, nil
}

// Login verifies credentials and returns the user (whose Token is the bearer).
func Login(store *data.Store, username, password string) (*data.User, error) {
	u, err := store.GetUserByUsername(username)
	if err != nil {
		if errors.Is(err, data.ErrNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	if !CheckPassword(u.PasswordHash, password) {
		return nil, ErrInvalidCredentials
	}
	return u, nil
}
